package types

import (
	"context"
	"fmt"
	"time"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	"github.com/IT-Kamianets/blockchain-core/conventions"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

const (
	// ModuleName is the module name, store key and module account.
	ModuleName = "market"
	// StoreKey is the key of the module store.
	StoreKey = ModuleName
	// GovModuleName is the default authority.
	GovModuleName = "gov"
	// FeeCollectorName is the module account that receives the fees when
	// fee_recipient is empty (the auth module's fee collector).
	FeeCollectorName = "fee_collector"
	// MaxFeeBps is the highest fee: 10% of the price.
	MaxFeeBps = 1000
	// BpsBase is 100%, in basis points.
	BpsBase = 10_000
	// MaxAllowedPriceDenoms limits the allowed_price_denoms parameter.
	MaxAllowedPriceDenoms = 100
	// MaxExpiriesPerBlock bounds the work of the end blocker. Listings that
	// are left over expire in the next blocks.
	MaxExpiriesPerBlock = 200
)

// Prefixes of the module store.
var (
	ParamsKey   = collections.NewPrefix(0)
	ListingsKey = collections.NewPrefix(1)
	NextIDKey   = collections.NewPrefix(2)
	BySellerKey = collections.NewPrefix(3)
	ByDenomKey  = collections.NewPrefix(4)
	ExpiryKey   = collections.NewPrefix(5)
)

// Event types, named with the framework conventions.
var (
	EventTypeListingCreated   = conventions.MustEventType(ModuleName, "listing_created")
	EventTypeListingCancelled = conventions.MustEventType(ModuleName, "listing_cancelled")
	EventTypeListingExpired   = conventions.MustEventType(ModuleName, "listing_expired")
	EventTypeBuy              = conventions.MustEventType(ModuleName, "buy")
	EventTypeParamsUpdated    = conventions.MustEventType(ModuleName, "params_updated")
)

// Event attribute keys of this module. The amount and denom keys come from
// blockchain-core conventions.
const (
	AttributeKeyListing   = "listing"
	AttributeKeySeller    = "seller"
	AttributeKeyBuyer     = "buyer"
	AttributeKeyPrice     = "price_per_unit"
	AttributeKeyPaid      = "paid"
	AttributeKeyFee       = "fee"
	AttributeKeyFeeBps    = "fee_bps"
	AttributeKeyRemaining = "remaining"
	AttributeKeyExpiresAt = "expires_at"
)

// Errors. Codes never change.
var (
	ErrInvalidSigner   = errorsmod.Register(ModuleName, 1100, "expected the module authority as signer")
	ErrInvalidAddress  = errorsmod.Register(ModuleName, 1101, "invalid address")
	ErrInvalidListing  = errorsmod.Register(ModuleName, 1102, "invalid listing")
	ErrListingNotFound = errorsmod.Register(ModuleName, 1103, "listing not found")
	ErrUnauthorized    = errorsmod.Register(ModuleName, 1104, "not allowed for this listing")
	ErrPriceDenom      = errorsmod.Register(ModuleName, 1105, "price denom not allowed")
	ErrInvalidQuantity = errorsmod.Register(ModuleName, 1106, "invalid quantity")
	ErrInvalidParams   = errorsmod.Register(ModuleName, 1107, "invalid params")
	ErrOverflow        = errorsmod.Register(ModuleName, 1108, "price too large")
)

// IsErr reports whether err is, or wraps, target.
func IsErr(err, target error) bool { return errorsmod.IsOf(err, target) }

// DefaultParams returns the default parameters: no fee, any price denom, no
// expiry.
func DefaultParams() Params { return Params{AllowedPriceDenoms: []string{}} }

// Validate checks the parameters. It does not know which addresses the bank
// module blocks; MsgUpdateParams checks fee_recipient against them.
func (p Params) Validate() error {
	if p.FeeBps > MaxFeeBps {
		return errorsmod.Wrapf(ErrInvalidParams, "fee_bps %d is above %d", p.FeeBps, MaxFeeBps)
	}
	if p.FeeRecipient != "" {
		if _, err := sdk.AccAddressFromBech32(p.FeeRecipient); err != nil {
			return errorsmod.Wrapf(ErrInvalidParams, "fee_recipient: %v", err)
		}
	}
	if len(p.AllowedPriceDenoms) > MaxAllowedPriceDenoms {
		return errorsmod.Wrapf(ErrInvalidParams, "at most %d allowed price denoms", MaxAllowedPriceDenoms)
	}
	seen := map[string]struct{}{}
	for _, d := range p.AllowedPriceDenoms {
		if err := sdk.ValidateDenom(d); err != nil {
			return errorsmod.Wrapf(ErrInvalidParams, "allowed price denom %q: %v", d, err)
		}
		if _, dup := seen[d]; dup {
			return errorsmod.Wrapf(ErrInvalidParams, "allowed price denom %s is listed twice", d)
		}
		seen[d] = struct{}{}
	}
	if p.MaxListingDuration < 0 {
		return errorsmod.Wrap(ErrInvalidParams, "max_listing_duration must not be negative")
	}
	return nil
}

// PriceDenomAllowed reports whether new listings may be priced in denom.
func (p Params) PriceDenomAllowed(denom string) bool {
	if len(p.AllowedPriceDenoms) == 0 {
		return true
	}
	for _, d := range p.AllowedPriceDenoms {
		if d == denom {
			return true
		}
	}
	return false
}

// Fee returns the fee of a price: price * fee_bps / 10000, rounded down.
func (p Params) Fee(total math.Int) (math.Int, error) {
	f, err := total.SafeMul(math.NewInt(int64(p.FeeBps)))
	if err != nil {
		return math.Int{}, errorsmod.Wrap(ErrOverflow, err.Error())
	}
	return f.QuoRaw(BpsBase), nil
}

// ValidateListingTerms checks the item and the price of a listing.
func ValidateListingTerms(item, price sdk.Coin) error {
	if err := item.Validate(); err != nil || !item.Amount.IsPositive() {
		return errorsmod.Wrapf(ErrInvalidListing, "item must be a positive coin: %v", err)
	}
	if err := price.Validate(); err != nil || !price.Amount.IsPositive() {
		return errorsmod.Wrapf(ErrInvalidListing, "price per unit must be a positive coin: %v", err)
	}
	if item.Denom == price.Denom {
		return errorsmod.Wrapf(ErrInvalidListing, "the price denom must differ from the item denom %s", item.Denom)
	}
	if _, err := item.Amount.SafeMul(price.Amount); err != nil {
		return errorsmod.Wrap(ErrOverflow, "the price of the whole listing does not fit")
	}
	return nil
}

// Total returns the price of quantity units of a listing.
func (l Listing) Total(quantity math.Int) (sdk.Coin, error) {
	t, err := l.PricePerUnit.Amount.SafeMul(quantity)
	if err != nil {
		return sdk.Coin{}, errorsmod.Wrap(ErrOverflow, err.Error())
	}
	return sdk.NewCoin(l.PricePerUnit.Denom, t), nil
}

// DefaultGenesis is the genesis state with default params and no listings.
func DefaultGenesis() *GenesisState {
	return &GenesisState{Params: DefaultParams(), Listings: []Listing{}, NextListingId: 1}
}

// Validate checks a genesis state. The module account must hold the items of
// the listings; the bank genesis carries that balance.
func (gs GenesisState) Validate() error {
	if err := gs.Params.Validate(); err != nil {
		return err
	}
	if gs.NextListingId == 0 {
		return fmt.Errorf("next_listing_id must be at least 1")
	}
	ids := map[uint64]struct{}{}
	for _, l := range gs.Listings {
		if l.Id == 0 || l.Id >= gs.NextListingId {
			return fmt.Errorf("listing id %d must be from 1 to next_listing_id - 1", l.Id)
		}
		if _, dup := ids[l.Id]; dup {
			return fmt.Errorf("listing %d is listed twice", l.Id)
		}
		ids[l.Id] = struct{}{}
		if _, err := sdk.AccAddressFromBech32(l.Seller); err != nil {
			return fmt.Errorf("listing %d: seller: %w", l.Id, err)
		}
		if err := ValidateListingTerms(l.Item, l.PricePerUnit); err != nil {
			return fmt.Errorf("listing %d: %w", l.Id, err)
		}
		if l.ExpiresAt != nil && l.ExpiresAt.Before(l.CreatedAt) {
			return fmt.Errorf("listing %d: expires before it was created", l.Id)
		}
	}
	return nil
}

// RegisterInterfaces registers the messages.
func RegisterInterfaces(registrar codectypes.InterfaceRegistry) {
	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateParams{}, &MsgCreateListing{}, &MsgCancelListing{}, &MsgBuy{})
	msgservice.RegisterMsgServiceDesc(registrar, &_Msg_serviceDesc)
}

// ExpiryTime returns the expiry of a listing created at t, or nil when
// listings do not expire.
func (p Params) ExpiryTime(t time.Time) *time.Time {
	if p.MaxListingDuration <= 0 {
		return nil
	}
	e := t.Add(p.MaxListingDuration)
	return &e
}

// BankKeeper is the part of the bank keeper the module uses.
type BankKeeper interface {
	SendCoins(ctx context.Context, fromAddr, toAddr sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromAccountToModule(ctx context.Context, senderAddr sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipientAddr sdk.AccAddress, amt sdk.Coins) error
	GetAllBalances(ctx context.Context, addr sdk.AccAddress) sdk.Coins
	BlockedAddr(addr sdk.AccAddress) bool
	SpendableCoins(ctx context.Context, addr sdk.AccAddress) sdk.Coins
}

// AuthKeeper is the part of the account keeper the module uses.
type AuthKeeper interface {
	GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI
	GetModuleAddress(moduleName string) sdk.AccAddress
}
