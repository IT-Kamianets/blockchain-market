package keeper

import (
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

// RegisterInvariants registers the escrow invariant. The SDK keeps the
// invariant registry for simulations; no module halts a chain on it.
func RegisterInvariants(ir sdk.InvariantRegistry, k Keeper) { //nolint:staticcheck // deprecated SDK interface, still used by simulations
	ir.RegisterRoute(types.ModuleName, "escrow", EscrowInvariant(k))
}

// EscrowInvariant checks that the module account holds exactly the items of
// the open listings.
func EscrowInvariant(k Keeper) sdk.Invariant { //nolint:staticcheck // deprecated SDK type, still used by simulations
	return func(ctx sdk.Context) (string, bool) {
		if err := k.CheckEscrow(ctx); err != nil {
			return sdk.FormatInvariant(types.ModuleName, "escrow", err.Error()), true
		}
		return sdk.FormatInvariant(types.ModuleName, "escrow", "the escrow holds exactly the open listings"), false
	}
}
