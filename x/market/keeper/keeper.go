// Package keeper holds the listings, their escrow and the sales.
package keeper

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/address"
	corestore "cosmossdk.io/core/store"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	"github.com/IT-Kamianets/blockchain-core/conventions"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

// Keeper stores the listings and moves the items and payments.
type Keeper struct {
	cdc          codec.BinaryCodec
	addressCodec address.Codec
	authority    []byte
	bank         types.BankKeeper

	Schema   collections.Schema
	Params   collections.Item[types.Params]
	NextID   collections.Sequence
	Listings collections.Map[uint64, types.Listing]
	// BySeller indexes open listings: (seller, listing).
	BySeller collections.KeySet[collections.Pair[string, uint64]]
	// ByDenom indexes open listings: (item denom, listing).
	ByDenom collections.KeySet[collections.Pair[string, uint64]]
	// Expiry is the queue of listings that expire: (unix nanoseconds, listing).
	Expiry collections.KeySet[collections.Pair[int64, uint64]]
}

// NewKeeper creates the keeper. It panics on an invalid authority.
func NewKeeper(storeService corestore.KVStoreService, cdc codec.BinaryCodec, addressCodec address.Codec, authority []byte, bank types.BankKeeper) Keeper {
	if _, err := addressCodec.BytesToString(authority); err != nil {
		panic(fmt.Sprintf("market: invalid authority %x: %s", authority, err))
	}
	sb := collections.NewSchemaBuilder(storeService)
	pairKey := collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)
	k := Keeper{
		cdc:          cdc,
		addressCodec: addressCodec,
		authority:    authority,
		bank:         bank,
		Params:       collections.NewItem(sb, types.ParamsKey, "params", codec.CollValue[types.Params](cdc)),
		NextID:       collections.NewSequence(sb, types.NextIDKey, "next_id"),
		Listings:     collections.NewMap(sb, types.ListingsKey, "listings", collections.Uint64Key, codec.CollValue[types.Listing](cdc)),
		BySeller:     collections.NewKeySet(sb, types.BySellerKey, "by_seller", pairKey),
		ByDenom:      collections.NewKeySet(sb, types.ByDenomKey, "by_denom", pairKey),
		Expiry:       collections.NewKeySet(sb, types.ExpiryKey, "expiry", collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
	}
	schema, err := sb.Build()
	if err != nil {
		panic(err)
	}
	k.Schema = schema
	return k
}

// GetAuthority returns the address that may change the params.
func (k Keeper) GetAuthority() []byte { return k.authority }

// ModuleAddress is the escrow account.
func ModuleAddress() sdk.AccAddress { return authtypes.NewModuleAddress(types.ModuleName) }

func now(ctx context.Context) time.Time {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	if t := sdkCtx.HeaderInfo().Time; !t.IsZero() {
		return t
	}
	return sdkCtx.BlockTime()
}

// GetListing returns an open listing or ErrListingNotFound.
func (k Keeper) GetListing(ctx context.Context, id uint64) (types.Listing, error) {
	l, err := k.Listings.Get(ctx, id)
	if errors.Is(err, collections.ErrNotFound) {
		return l, errorsmod.Wrapf(types.ErrListingNotFound, "listing %d", id)
	}
	return l, err
}

// setListing stores a listing with its indexes.
func (k Keeper) setListing(ctx context.Context, l types.Listing) error {
	if err := k.Listings.Set(ctx, l.Id, l); err != nil {
		return err
	}
	if err := k.BySeller.Set(ctx, collections.Join(l.Seller, l.Id)); err != nil {
		return err
	}
	if err := k.ByDenom.Set(ctx, collections.Join(l.Item.Denom, l.Id)); err != nil {
		return err
	}
	if l.ExpiresAt != nil {
		return k.Expiry.Set(ctx, collections.Join(l.ExpiresAt.UnixNano(), l.Id))
	}
	return nil
}

// removeListing deletes a listing and its indexes.
func (k Keeper) removeListing(ctx context.Context, l types.Listing) error {
	if err := k.Listings.Remove(ctx, l.Id); err != nil {
		return err
	}
	if err := k.BySeller.Remove(ctx, collections.Join(l.Seller, l.Id)); err != nil {
		return err
	}
	if err := k.ByDenom.Remove(ctx, collections.Join(l.Item.Denom, l.Id)); err != nil {
		return err
	}
	if l.ExpiresAt != nil {
		return k.Expiry.Remove(ctx, collections.Join(l.ExpiresAt.UnixNano(), l.Id))
	}
	return nil
}

// close returns what is left of a listing to its seller and removes it.
func (k Keeper) close(ctx context.Context, l types.Listing, eventType string) error {
	seller, err := k.addressCodec.StringToBytes(l.Seller)
	if err != nil {
		return err
	}
	if l.Item.Amount.IsPositive() {
		if err := k.bank.SendCoinsFromModuleToAccount(ctx, types.ModuleName, seller, sdk.NewCoins(l.Item)); err != nil {
			return err
		}
	}
	if err := k.removeListing(ctx, l); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(eventType,
		sdk.NewAttribute(types.AttributeKeyListing, strconv.FormatUint(l.Id, 10)),
		sdk.NewAttribute(types.AttributeKeySeller, l.Seller),
		sdk.NewAttribute(conventions.AttributeKeyAmount, l.Item.String()),
	))
	return nil
}

// EndBlocker returns the items of expired listings to their sellers, at most
// MaxExpiriesPerBlock listings per block.
func (k Keeper) EndBlocker(ctx context.Context) error {
	t := now(ctx)
	var due []uint64
	rng := new(collections.Range[collections.Pair[int64, uint64]]).EndInclusive(collections.Join(t.UnixNano(), uint64(1<<63)))
	if err := k.Expiry.Walk(ctx, rng, func(key collections.Pair[int64, uint64]) (bool, error) {
		due = append(due, key.K2())
		return len(due) >= types.MaxExpiriesPerBlock, nil
	}); err != nil {
		return err
	}
	for _, id := range due {
		l, err := k.GetListing(ctx, id)
		if err != nil {
			return fmt.Errorf("market: expire listing %d: %w", id, err)
		}
		if err := k.close(ctx, l, types.EventTypeListingExpired); err != nil {
			return fmt.Errorf("market: expire listing %d: %w", id, err)
		}
	}
	return nil
}

// Escrowed returns the sum of the items of every open listing.
func (k Keeper) Escrowed(ctx context.Context) (sdk.Coins, error) {
	total := sdk.NewCoins()
	err := k.Listings.Walk(ctx, nil, func(_ uint64, l types.Listing) (bool, error) {
		total = total.Add(l.Item)
		return false, nil
	})
	return total, err
}

// CheckEscrow verifies that the module account holds exactly the items of
// the open listings. Coins sent to the module account some other way break
// it, which is why the module account belongs in the bank module's blocked
// addresses.
func (k Keeper) CheckEscrow(ctx context.Context) error {
	want, err := k.Escrowed(ctx)
	if err != nil {
		return err
	}
	have := k.bank.GetAllBalances(ctx, ModuleAddress())
	if !have.Equal(want) {
		return fmt.Errorf("market escrow holds %s, open listings need %s", have, want)
	}
	return nil
}

// payFee sends the fee from the buyer to the fee recipient: an address, or
// the fee collector module account when the parameter is empty.
func (k Keeper) payFee(ctx context.Context, buyer sdk.AccAddress, fee sdk.Coin, params types.Params) error {
	if !fee.Amount.IsPositive() {
		return nil
	}
	if params.FeeRecipient == "" {
		return k.bank.SendCoinsFromAccountToModule(ctx, buyer, types.FeeCollectorName, sdk.NewCoins(fee))
	}
	to, err := k.addressCodec.StringToBytes(params.FeeRecipient)
	if err != nil {
		return err
	}
	return k.bank.SendCoins(ctx, buyer, to, sdk.NewCoins(fee))
}

// InitGenesis stores a genesis state and rebuilds the indexes and the expiry
// queue.
func (k Keeper) InitGenesis(ctx context.Context, gs types.GenesisState) error {
	if err := k.Params.Set(ctx, gs.Params); err != nil {
		return err
	}
	if err := k.NextID.Set(ctx, gs.NextListingId); err != nil {
		return err
	}
	for _, l := range gs.Listings {
		if err := k.setListing(ctx, l); err != nil {
			return err
		}
	}
	return nil
}

// ExportGenesis returns the whole state.
func (k Keeper) ExportGenesis(ctx context.Context) (*types.GenesisState, error) {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, err
	}
	next, err := k.NextID.Peek(ctx)
	if err != nil {
		return nil, err
	}
	gs := &types.GenesisState{Params: params, Listings: []types.Listing{}, NextListingId: next}
	err = k.Listings.Walk(ctx, nil, func(_ uint64, l types.Listing) (bool, error) {
		gs.Listings = append(gs.Listings, l)
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return gs, nil
}

// subtract returns the listing with quantity items fewer.
func subtract(l types.Listing, quantity math.Int) types.Listing {
	l.Item = sdk.NewCoin(l.Item.Denom, l.Item.Amount.Sub(quantity))
	return l
}
