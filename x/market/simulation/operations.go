// Package simulation sends random market messages during the Cosmos SDK
// simulation.
package simulation

import (
	"math/rand"

	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"
	"github.com/cosmos/cosmos-sdk/x/simulation"

	"github.com/IT-Kamianets/blockchain-market/x/market/keeper"
	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

func deliver(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, txGen client.TxConfig,
	ak types.AuthKeeper, bk types.BankKeeper, acc simtypes.Account, msg sdk.Msg, spent sdk.Coins,
) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
	return simulation.GenAndDeliverTxWithRandFees(simulation.OperationInput{
		R: r, App: app, TxGen: txGen, Cdc: codec.NewProtoCodec(nil), Msg: msg, CoinsSpentInMsg: spent,
		Context: ctx, SimAccount: acc, AccountKeeper: ak, Bankkeeper: bk, ModuleName: types.ModuleName,
	})
}

// SimulateMsgCreateListing lists part of an account's balance of one denom,
// priced in another denom it has seen on an account. Simulations usually
// have a single denom; then the listing is priced in a denom nobody holds,
// which still exercises escrow, cancel and expiry.
func SimulateMsgCreateListing(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	return func(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, accs []simtypes.Account, _ string,
	) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		typeURL := sdk.MsgTypeURL(&types.MsgCreateListing{})
		acc, _ := simtypes.RandomAcc(r, accs)
		spendable := bk.SpendableCoins(ctx, acc.Address)
		if spendable.Empty() {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "no funds"), nil, nil
		}
		c := spendable[r.Intn(len(spendable))]
		amount := c.Amount.QuoRaw(20)
		if amount.LT(math.NewInt(10)) {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "balance too small"), nil, nil
		}
		params, err := k.Params.Get(ctx)
		if err != nil {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "no params"), nil, err
		}
		// Price it in the most held other denom of another account, so buyers
		// are likely to exist.
		priceDenom, most := "", math.ZeroInt()
		other, _ := simtypes.RandomAcc(r, accs)
		for _, pc := range bk.SpendableCoins(ctx, other.Address) {
			if pc.Denom != c.Denom && params.PriceDenomAllowed(pc.Denom) && pc.Amount.GT(most) {
				priceDenom, most = pc.Denom, pc.Amount
			}
		}
		if priceDenom == "" {
			priceDenom = "simprice"
			if c.Denom == priceDenom || !params.PriceDenomAllowed(priceDenom) {
				return simtypes.NoOpMsg(types.ModuleName, typeURL, "no price denom"), nil, nil
			}
		}
		msg := &types.MsgCreateListing{
			Seller:       acc.Address.String(),
			Item:         sdk.NewCoin(c.Denom, amount),
			PricePerUnit: sdk.NewCoin(priceDenom, math.NewInt(int64(1+r.Intn(3)))),
		}
		return deliver(r, app, ctx, txGen, ak, bk, acc, msg, sdk.NewCoins(msg.Item))
	}
}

// randomListing picks an open listing.
func randomListing(r *rand.Rand, ctx sdk.Context, k keeper.Keeper) (types.Listing, bool) {
	var ls []types.Listing
	_ = k.Listings.Walk(ctx, nil, func(_ uint64, l types.Listing) (bool, error) {
		ls = append(ls, l)
		return len(ls) >= 100, nil
	})
	if len(ls) == 0 {
		return types.Listing{}, false
	}
	return ls[r.Intn(len(ls))], true
}

// SimulateMsgBuy buys what a random account can afford of a random listing.
func SimulateMsgBuy(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	return func(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, accs []simtypes.Account, _ string,
	) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		typeURL := sdk.MsgTypeURL(&types.MsgBuy{})
		l, ok := randomListing(r, ctx, k)
		if !ok {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "no listing"), nil, nil
		}
		// The first account, from a random start, that can afford one unit
		// with half of its balance (the other half pays the fees).
		var (
			buyer    simtypes.Account
			quantity math.Int
		)
		start := r.Intn(len(accs))
		for i := range accs {
			a := accs[(start+i)%len(accs)]
			if a.Address.String() == l.Seller {
				continue
			}
			budget := bk.SpendableCoins(ctx, a.Address).AmountOf(l.PricePerUnit.Denom).QuoRaw(2)
			if q := math.MinInt(budget.Quo(l.PricePerUnit.Amount), l.Item.Amount); q.IsPositive() {
				buyer, quantity = a, q
				break
			}
		}
		if quantity.IsNil() {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "nobody can afford it"), nil, nil
		}
		quantity = math.MinInt(quantity, math.NewInt(1_000_000))
		quantity = math.NewInt(1).Add(math.NewInt(r.Int63n(quantity.Int64())))
		msg := &types.MsgBuy{Buyer: buyer.Address.String(), ListingId: l.Id, Quantity: quantity}
		total, err := l.Total(quantity)
		if err != nil {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "overflow"), nil, nil
		}
		return deliver(r, app, ctx, txGen, ak, bk, buyer, msg, sdk.NewCoins(total))
	}
}

// SimulateMsgCancelListing cancels a random listing whose seller is a
// simulation account.
func SimulateMsgCancelListing(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	return func(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, accs []simtypes.Account, _ string,
	) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		typeURL := sdk.MsgTypeURL(&types.MsgCancelListing{})
		l, ok := randomListing(r, ctx, k)
		if !ok {
			return simtypes.NoOpMsg(types.ModuleName, typeURL, "no listing"), nil, nil
		}
		for _, a := range accs {
			if a.Address.String() == l.Seller {
				return deliver(r, app, ctx, txGen, ak, bk, a, &types.MsgCancelListing{Seller: l.Seller, ListingId: l.Id}, nil)
			}
		}
		return simtypes.NoOpMsg(types.ModuleName, typeURL, "seller is not a simulation account"), nil, nil
	}
}
