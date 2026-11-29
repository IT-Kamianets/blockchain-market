package market

import (
	"math/rand"

	"github.com/cosmos/cosmos-sdk/types/module"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"
	"github.com/cosmos/cosmos-sdk/x/simulation"

	msim "github.com/IT-Kamianets/blockchain-market/x/market/simulation"
	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

// GenerateGenesisState: default params and no listings.
func (AppModule) GenerateGenesisState(simState *module.SimulationState) {
	simState.GenState[types.ModuleName] = simState.Cdc.MustMarshalJSON(types.DefaultGenesis())
}

// RegisterStoreDecoder registers nothing: collections decode themselves.
func (AppModule) RegisterStoreDecoder(simtypes.StoreDecoderRegistry) {}

// WeightedOperations create listings, buy from them and cancel them.
func (am AppModule) WeightedOperations(simState module.SimulationState) []simtypes.WeightedOperation {
	weight := func(key string, def int) int {
		var w int
		simState.AppParams.GetOrGenerate(key, &w, nil, func(*rand.Rand) { w = def })
		return w
	}
	return []simtypes.WeightedOperation{
		simulation.NewWeightedOperation(weight("op_weight_msg_market_create_listing", 30),
			msim.SimulateMsgCreateListing(am.authKeeper, am.bankKeeper, am.keeper, simState.TxConfig)),
		simulation.NewWeightedOperation(weight("op_weight_msg_market_buy", 40),
			msim.SimulateMsgBuy(am.authKeeper, am.bankKeeper, am.keeper, simState.TxConfig)),
		simulation.NewWeightedOperation(weight("op_weight_msg_market_cancel_listing", 10),
			msim.SimulateMsgCancelListing(am.authKeeper, am.bankKeeper, am.keeper, simState.TxConfig)),
	}
}

// ProposalMsgs returns no governance proposals.
func (AppModule) ProposalMsgs(module.SimulationState) []simtypes.WeightedProposalMsg { return nil }
