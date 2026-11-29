package market_test

import (
	"context"
	"math/big"
	"os"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/cosmos/cosmos-sdk/types/query"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"

	"github.com/IT-Kamianets/blockchain-testing/chaintest"

	"github.com/IT-Kamianets/blockchain-market/x/market/keeper"
	market "github.com/IT-Kamianets/blockchain-market/x/market/module"
	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

func TestMain(m *testing.M) {
	if err := chaintest.UsePrefix("demo"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

const (
	sword = "factory/demo1game/sword"
	relic = "factory/demo1game/relic" // supply one: a unique item
)

type env struct {
	*chaintest.App
	k                   keeper.Keeper
	q                   types.QueryClient
	alice, bob, carol   string
	aliceAcc, bobAcc    sdk.AccAddress
	carolAcc, collector sdk.AccAddress
}

// setup builds the app and gives alice 100 swords and the relic, and carol
// some coins.
func setup(t testing.TB) *env {
	e := bare(t)
	e.Fund(e.aliceAcc, sdk.NewCoins(sdk.NewInt64Coin(sword, 100), sdk.NewInt64Coin(relic, 1)))
	e.Fund(e.carolAcc, sdk.NewCoins(sdk.NewInt64Coin("udemo", 1_000_000)))
	return e
}

// bare builds the app with only the balances of the chain spec, for
// importing a genesis state.
func bare(t testing.TB) *env {
	var k keeper.Keeper
	app := chaintest.NewApp(t, chaintest.Options{
		Spec:           "testdata/chain.yaml",
		StoreKeys:      []string{types.StoreKey},
		ModuleAccounts: map[string][]string{types.ModuleName: nil, authtypes.FeeCollectorName: nil},
		Codecs:         []module.AppModuleBasic{market.AppModule{}},
		Modules: func(a *chaintest.App) map[string]appmodule.AppModule {
			k = keeper.NewKeeper(a.StoreService(types.StoreKey), a.Codec, a.AddressCodec, a.AuthorityBytes(), a.BankKeeper)
			return map[string]appmodule.AppModule{types.ModuleName: market.NewAppModule(a.Codec, k, a.AccountKeeper, a.BankKeeper)}
		},
	})
	e := &env{
		App: app, k: k, q: types.NewQueryClient(app.QueryConn()),
		aliceAcc: app.Account("alice"), bobAcc: app.Account("bob"), carolAcc: app.Account("carol"),
		collector: authtypes.NewModuleAddress(authtypes.FeeCollectorName),
	}
	e.alice, e.bob, e.carol = app.Address(e.aliceAcc), app.Address(e.bobAcc), app.Address(e.carolAcc)
	return e
}

func demo(n int64) sdk.Coin { return sdk.NewInt64Coin("udemo", n) }

// maxInt is the largest amount a coin can hold: 2^256 - 1.
func maxInt() math.Int {
	return math.NewIntFromBigInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)))
}

func (e *env) list(t *testing.T, item, price sdk.Coin) uint64 {
	t.Helper()
	res := e.MustDeliver(&types.MsgCreateListing{Seller: e.alice, Item: item, PricePerUnit: price})
	var out types.MsgCreateListingResponse
	e.Unpack(res, &out)
	return out.Id
}

func (e *env) bal(addr sdk.AccAddress, denom string) int64 { return e.Balance(addr, denom).Int64() }

func (e *env) escrowOK(t *testing.T) {
	t.Helper()
	if err := e.k.CheckEscrow(e.Context()); err != nil {
		t.Fatal(err)
	}
	if msg, broken := keeper.EscrowInvariant(e.k)(e.Ctx()); broken {
		t.Fatal(msg)
	}
}

func wantErr(t *testing.T, err, target error) {
	t.Helper()
	if !types.IsErr(err, target) {
		t.Fatalf("expected %v, got %v", target, err)
	}
}

func TestListBuyPartlyThenAll(t *testing.T) {
	e := setup(t)
	alice0, bob0 := e.bal(e.aliceAcc, "udemo"), e.bal(e.bobAcc, "udemo")
	id := e.list(t, sdk.NewInt64Coin(sword, 10), demo(50))
	if id != 1 {
		t.Fatalf("first listing id %d", id)
	}
	if e.bal(e.aliceAcc, sword) != 90 || e.bal(keeper.ModuleAddress(), sword) != 10 {
		t.Fatal("the items must move into escrow")
	}
	e.escrowOK(t)

	res := e.MustDeliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(4)})
	var out types.MsgBuyResponse
	e.Unpack(res, &out)
	if !out.Paid.Equal(demo(200)) || !out.Fee.IsZero() {
		t.Fatalf("paid %s fee %s", out.Paid, out.Fee)
	}
	if got, _ := res.Attribute(types.EventTypeBuy, types.AttributeKeyRemaining); got != "6" {
		t.Fatalf("remaining attribute %q", got)
	}
	if e.bal(e.bobAcc, sword) != 4 || e.bal(e.bobAcc, "udemo") != bob0-200 || e.bal(e.aliceAcc, "udemo") != alice0+200 {
		t.Fatal("balances after a partial buy")
	}
	l, err := e.k.GetListing(e.Context(), id)
	if err != nil || !l.Item.Amount.Equal(math.NewInt(6)) {
		t.Fatalf("listing after a partial buy %+v %v", l, err)
	}
	e.escrowOK(t)

	_, err = e.Deliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(7)})
	wantErr(t, err, types.ErrInvalidQuantity)
	e.MustDeliver(&types.MsgBuy{Buyer: e.carol, ListingId: id, Quantity: math.NewInt(6)})
	if _, err := e.k.GetListing(e.Context(), id); !types.IsErr(err, types.ErrListingNotFound) {
		t.Fatal("a sold out listing is removed")
	}
	if e.bal(e.carolAcc, sword) != 6 || e.bal(keeper.ModuleAddress(), sword) != 0 {
		t.Fatal("carol gets the rest")
	}
	e.escrowOK(t)
	if r, _ := e.q.Listings(context.Background(), &types.QueryListingsRequest{Seller: e.alice}); len(r.Listings) != 0 {
		t.Fatal("the seller index is cleaned up")
	}
}

func TestUniqueItem(t *testing.T) {
	e := setup(t)
	id := e.list(t, sdk.NewInt64Coin(relic, 1), demo(1000))
	e.MustDeliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(1)})
	if e.bal(e.bobAcc, relic) != 1 || e.bal(e.aliceAcc, relic) != 0 {
		t.Fatal("the unique item changes hands")
	}
	e.escrowOK(t)
}

func TestFeeGoesToTheFeeCollectorByDefault(t *testing.T) {
	e := setup(t)
	e.MustDeliver(&types.MsgUpdateParams{Authority: e.Authority, Params: types.Params{FeeBps: 250}})
	alice0 := e.bal(e.aliceAcc, "udemo")
	id := e.list(t, sdk.NewInt64Coin(sword, 10), demo(99))
	res := e.MustDeliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(3)})
	var out types.MsgBuyResponse
	e.Unpack(res, &out)
	// 297 * 2.5% = 7.425, rounded down to 7.
	if !out.Paid.Equal(demo(297)) || !out.Fee.Equal(demo(7)) {
		t.Fatalf("paid %s fee %s", out.Paid, out.Fee)
	}
	if e.bal(e.collector, "udemo") != 7 || e.bal(e.aliceAcc, "udemo") != alice0+290 {
		t.Fatal("the fee goes to the fee collector, the rest to the seller")
	}
}

func TestFeeToAnAddress(t *testing.T) {
	e := setup(t)
	treasury := e.Account("treasury")
	e.MustDeliver(&types.MsgUpdateParams{Authority: e.Authority, Params: types.Params{FeeBps: 1000, FeeRecipient: e.Address(treasury)}})
	id := e.list(t, sdk.NewInt64Coin(sword, 10), demo(100))
	e.MustDeliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(10)})
	if e.bal(treasury, "udemo") != 100 || e.bal(e.collector, "udemo") != 0 {
		t.Fatal("10% of 1000 goes to the treasury")
	}
}

func TestCancelReturnsTheItems(t *testing.T) {
	e := setup(t)
	id := e.list(t, sdk.NewInt64Coin(sword, 10), demo(5))
	e.MustDeliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(2)})
	_, err := e.Deliver(&types.MsgCancelListing{Seller: e.bob, ListingId: id})
	wantErr(t, err, types.ErrUnauthorized)
	_, err = e.Deliver(&types.MsgCancelListing{Seller: e.alice, ListingId: 99})
	wantErr(t, err, types.ErrListingNotFound)

	res := e.MustDeliver(&types.MsgCancelListing{Seller: e.alice, ListingId: id})
	var out types.MsgCancelListingResponse
	e.Unpack(res, &out)
	if !out.Returned.Equal(sdk.NewInt64Coin(sword, 8)) || e.bal(e.aliceAcc, sword) != 98 {
		t.Fatalf("returned %s", out.Returned)
	}
	if _, ok := res.Event(types.EventTypeListingCancelled); !ok {
		t.Fatal("no cancel event")
	}
	_, err = e.Deliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(1)})
	wantErr(t, err, types.ErrListingNotFound)
	e.escrowOK(t)
}

func TestListingsExpire(t *testing.T) {
	e := setup(t)
	e.MustDeliver(&types.MsgUpdateParams{Authority: e.Authority, Params: types.Params{MaxListingDuration: 8 * time.Second}})
	id := e.list(t, sdk.NewInt64Coin(sword, 10), demo(5))
	l, _ := e.k.GetListing(e.Context(), id)
	if l.ExpiresAt == nil || !l.ExpiresAt.Equal(e.Ctx().BlockTime().Add(8*time.Second)) {
		t.Fatalf("expiry %v", l.ExpiresAt)
	}
	e.NextBlock() // +5s
	if _, err := e.k.GetListing(e.Context(), id); err != nil {
		t.Fatal("expired too early")
	}
	e.NextBlock() // +10s
	if _, err := e.k.GetListing(e.Context(), id); !types.IsErr(err, types.ErrListingNotFound) {
		t.Fatal("the listing must expire")
	}
	if e.bal(e.aliceAcc, sword) != 100 {
		t.Fatal("the items go back to the seller")
	}
	e.escrowOK(t)
	if has, _ := e.k.Expiry.Has(e.Context(), collections.Join(l.ExpiresAt.UnixNano(), l.Id)); has {
		t.Fatal("the expiry queue is cleaned up")
	}
}

func TestValidation(t *testing.T) {
	e := setup(t)
	base := types.MsgCreateListing{Seller: e.alice, Item: sdk.NewInt64Coin(sword, 10), PricePerUnit: demo(5)}
	cases := map[string]func(m *types.MsgCreateListing){
		"zero items":       func(m *types.MsgCreateListing) { m.Item = sdk.NewInt64Coin(sword, 0) },
		"zero price":       func(m *types.MsgCreateListing) { m.PricePerUnit = demo(0) },
		"same denom":       func(m *types.MsgCreateListing) { m.PricePerUnit = sdk.NewInt64Coin(sword, 1) },
		"more than owned":  func(m *types.MsgCreateListing) { m.Item = sdk.NewInt64Coin(sword, 101) },
		"bad seller":       func(m *types.MsgCreateListing) { m.Seller = "demo1nope" },
		"overflowing sale": func(m *types.MsgCreateListing) { m.PricePerUnit.Amount = maxInt() },
	}
	for name, mutate := range cases {
		m := base
		mutate(&m)
		if _, err := e.Deliver(&m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	e.MustDeliver(&types.MsgUpdateParams{Authority: e.Authority, Params: types.Params{AllowedPriceDenoms: []string{"uwcoin"}}})
	_, err := e.Deliver(&base)
	wantErr(t, err, types.ErrPriceDenom)
	e.MustDeliver(&types.MsgUpdateParams{Authority: e.Authority, Params: types.Params{AllowedPriceDenoms: []string{"uwcoin", "udemo"}}})
	id := e.list(t, base.Item, base.PricePerUnit)

	_, err = e.Deliver(&types.MsgBuy{Buyer: e.alice, ListingId: id, Quantity: math.NewInt(1)})
	wantErr(t, err, types.ErrUnauthorized)
	_, err = e.Deliver(&types.MsgBuy{Buyer: e.bob, ListingId: id, Quantity: math.NewInt(0)})
	wantErr(t, err, types.ErrInvalidQuantity)
	poor := e.Address(e.Account("nobody"))
	if _, err := e.Deliver(&types.MsgBuy{Buyer: poor, ListingId: id, Quantity: math.NewInt(1)}); err == nil {
		t.Fatal("a buyer without funds must fail")
	}
	e.escrowOK(t)

	params := map[string]types.Params{
		"fee above 10%":     {FeeBps: 1001},
		"bad recipient":     {FeeRecipient: "nope"},
		"blocked recipient": {FeeRecipient: e.Address(keeper.ModuleAddress())},
		"bad denom":         {AllowedPriceDenoms: []string{"1x"}},
		"duplicate denom":   {AllowedPriceDenoms: []string{"udemo", "udemo"}},
		"negative duration": {MaxListingDuration: -time.Second},
	}
	for name, p := range params {
		if _, err := e.Deliver(&types.MsgUpdateParams{Authority: e.Authority, Params: p}); !types.IsErr(err, types.ErrInvalidParams) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = e.Deliver(&types.MsgUpdateParams{Authority: e.alice, Params: types.DefaultParams()})
	wantErr(t, err, types.ErrInvalidSigner)
}

func TestQueries(t *testing.T) {
	e := setup(t)
	e.Fund(e.bobAcc, sdk.NewCoins(sdk.NewInt64Coin(sword, 5)))
	a1 := e.list(t, sdk.NewInt64Coin(sword, 1), demo(5))
	e.list(t, sdk.NewInt64Coin(relic, 1), demo(5))
	e.list(t, sdk.NewInt64Coin(sword, 2), demo(5))
	e.MustDeliver(&types.MsgCreateListing{Seller: e.bob, Item: sdk.NewInt64Coin(sword, 5), PricePerUnit: demo(4)})
	ctx := context.Background()

	if r, err := e.q.Listing(ctx, &types.QueryListingRequest{Id: a1}); err != nil || r.Listing.Seller != e.alice {
		t.Fatalf("listing %v %v", r, err)
	}
	if _, err := e.q.Listing(ctx, &types.QueryListingRequest{Id: 42}); err == nil {
		t.Fatal("unknown listing must fail")
	}
	count := func(req *types.QueryListingsRequest) int {
		t.Helper()
		r, err := e.q.Listings(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return len(r.Listings)
	}
	for name, c := range map[string]struct {
		req  *types.QueryListingsRequest
		want int
	}{
		"all":              {&types.QueryListingsRequest{}, 4},
		"alice":            {&types.QueryListingsRequest{Seller: e.alice}, 3},
		"bob":              {&types.QueryListingsRequest{Seller: e.bob}, 1},
		"swords":           {&types.QueryListingsRequest{Denom: sword}, 3},
		"alice's swords":   {&types.QueryListingsRequest{Seller: e.alice, Denom: sword}, 2},
		"carol":            {&types.QueryListingsRequest{Seller: e.carol}, 0},
		"first page of 2":  {&types.QueryListingsRequest{Pagination: &query.PageRequest{Limit: 2}}, 2},
		"alice, page of 1": {&types.QueryListingsRequest{Seller: e.alice, Pagination: &query.PageRequest{Limit: 1}}, 1},
	} {
		if got := count(c.req); got != c.want {
			t.Errorf("%s: %d listings, want %d", name, got, c.want)
		}
	}
	r, _ := e.q.Listings(ctx, &types.QueryListingsRequest{Seller: e.alice, Denom: sword, Pagination: &query.PageRequest{Limit: 1}})
	r2, _ := e.q.Listings(ctx, &types.QueryListingsRequest{Seller: e.alice, Denom: sword, Pagination: &query.PageRequest{Key: r.Pagination.NextKey}})
	if len(r.Listings) != 1 || len(r2.Listings) != 1 || r.Listings[0].Id == r2.Listings[0].Id {
		t.Fatalf("pages %v %v", r.Listings, r2.Listings)
	}
}

func TestInvariantCatchesStrayCoins(t *testing.T) {
	e := setup(t)
	e.list(t, sdk.NewInt64Coin(sword, 10), demo(5))
	e.escrowOK(t)
	stray := sdk.NewCoins(sdk.NewInt64Coin(sword, 1))
	if err := e.BankKeeper.MintCoins(e.Context(), minttypes.ModuleName, stray); err != nil {
		t.Fatal(err)
	}
	if err := e.BankKeeper.SendCoinsFromModuleToModule(e.Context(), minttypes.ModuleName, types.ModuleName, stray); err != nil {
		t.Fatal(err)
	}
	if _, broken := keeper.EscrowInvariant(e.k)(e.Ctx()); !broken {
		t.Fatal("the invariant must catch coins that no listing accounts for")
	}
}

func TestGenesisKeepsListingsAndExpiry(t *testing.T) {
	build := func(t testing.TB) *chaintest.App { return bare(t).App }
	fill := func(app *chaintest.App) {
		app.Fund(app.Account("alice"), sdk.NewCoins(sdk.NewInt64Coin(sword, 100), sdk.NewInt64Coin(relic, 1)))
		alice := app.Address(app.Account("alice"))
		gov := app.Authority
		app.MustDeliver(&types.MsgUpdateParams{Authority: gov, Params: types.Params{FeeBps: 100, AllowedPriceDenoms: []string{"udemo"}, MaxListingDuration: 8 * time.Second}})
		app.MustDeliver(&types.MsgCreateListing{Seller: alice, Item: sdk.NewInt64Coin(sword, 10), PricePerUnit: demo(5)})
		app.MustDeliver(&types.MsgCreateListing{Seller: alice, Item: sdk.NewInt64Coin(relic, 1), PricePerUnit: demo(500)})
		app.MustDeliver(&types.MsgBuy{Buyer: app.Address(app.Account("bob")), ListingId: 1, Quantity: math.NewInt(3)})
	}
	chaintest.GenesisRoundTrip(t, build, fill)

	first := bare(t)
	fill(first.App)
	exported := first.ExportGenesis()
	second := bare(t)
	second.InitGenesis(exported)
	second.escrowOK(t)
	if r, _ := second.q.Listings(context.Background(), &types.QueryListingsRequest{Denom: sword}); len(r.Listings) != 1 || !r.Listings[0].Item.Amount.Equal(math.NewInt(7)) {
		t.Fatalf("imported indexes: %v", r)
	}
	// The expiry queue is rebuilt from genesis.
	second.NextBlock()
	second.NextBlock()
	if r, _ := second.q.Listings(context.Background(), &types.QueryListingsRequest{}); len(r.Listings) != 0 {
		t.Fatalf("imported listings must expire: %v", r.Listings)
	}
	second.escrowOK(t)
}

func TestGenesisValidation(t *testing.T) {
	if err := types.DefaultGenesis().Validate(); err != nil {
		t.Fatal(err)
	}
	seller := sdk.AccAddress(make([]byte, 20)).String()
	ok := types.Listing{Id: 1, Seller: seller, Item: sdk.NewInt64Coin(sword, 1), PricePerUnit: demo(1)}
	cases := map[string]types.GenesisState{
		"next id zero":   {Params: types.DefaultParams(), NextListingId: 0},
		"id too high":    {Params: types.DefaultParams(), NextListingId: 1, Listings: []types.Listing{ok}},
		"duplicate":      {Params: types.DefaultParams(), NextListingId: 2, Listings: []types.Listing{ok, ok}},
		"same denoms":    {Params: types.DefaultParams(), NextListingId: 2, Listings: []types.Listing{{Id: 1, Seller: seller, Item: demo(1), PricePerUnit: demo(1)}}},
		"bad seller":     {Params: types.DefaultParams(), NextListingId: 2, Listings: []types.Listing{{Id: 1, Seller: "x", Item: ok.Item, PricePerUnit: ok.PricePerUnit}}},
		"invalid params": {Params: types.Params{FeeBps: 5000}, NextListingId: 1},
	}
	for name, gs := range cases {
		if err := gs.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestModuleRunsOnANetwork(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a network")
	}
	n := chaintest.Network(t, chaintest.NetworkOptions{
		AppConfig: chaintest.AppConfig(chaintest.AppConfigOptions{
			Prefix:  "demo",
			Modules: []chaintest.ExtraModule{{Name: types.ModuleName, Config: &types.Module{}}},
		}),
		Spec: "testdata/chain.yaml",
	})
	if _, err := n.WaitForHeightWithTimeout(3, time.Minute); err != nil {
		t.Fatal(err)
	}
	q := types.NewQueryClient(n.Validators[0].ClientCtx)
	if r, err := q.Params(context.Background(), &types.QueryParamsRequest{}); err != nil || r.Params.FeeBps != 0 {
		t.Fatalf("params over gRPC: %v %v", r, err)
	}
}
