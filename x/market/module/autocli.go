package market

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

// AutoCLIOptions describes `<chain>d tx market ...` and `<chain>d query market ...`.
func (am AppModule) AutoCLIOptions() *autocliv1.ModuleOptions {
	return &autocliv1.ModuleOptions{
		Query: &autocliv1.ServiceCommandDescriptor{
			Service: types.Query_serviceDesc.ServiceName,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "Params", Use: "params", Short: "Show the module parameters"},
				{RpcMethod: "Listing", Use: "listing [id]", Short: "Show an open listing", PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{
					RpcMethod: "Listings",
					Use:       "listings",
					Short:     "List the open listings, optionally of one seller (--seller) or item denom (--denom)",
					Example:   "listings --denom factory/demo1.../sword",
				},
			},
		},
		Tx: &autocliv1.ServiceCommandDescriptor{
			Service: types.Msg_serviceDesc.ServiceName,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "UpdateParams", Skip: true},
				{
					RpcMethod:      "CreateListing",
					Use:            "create-listing [item] [price-per-unit]",
					Short:          "Move items into the market escrow and offer them at a price per base unit",
					Example:        "create-listing 10factory/demo1.../sword 5000udemo --from alice",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "item"}, {ProtoField: "price_per_unit"}},
				},
				{
					RpcMethod:      "CancelListing",
					Use:            "cancel-listing [listing-id]",
					Short:          "Close your listing and get the items back",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "listing_id"}},
				},
				{
					RpcMethod:      "Buy",
					Use:            "buy [listing-id] [quantity]",
					Short:          "Buy some or all items of a listing",
					Example:        "buy 1 3 --from bob",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "listing_id"}, {ProtoField: "quantity"}},
				},
			},
		},
	}
}
