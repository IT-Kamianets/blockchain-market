# blockchain-market

A player-to-player marketplace for chains of the
[IT Kamianets Chain Framework](https://chain.itkamianets.com), as a Cosmos SDK
module: sellers list items held in escrow, buyers pay the price and receive
them, and an optional fee goes to a fee account.

An item is any bank denom: a fungible token made with
[blockchain-token](https://github.com/IT-Kamianets/blockchain-token)
(`factory/<creator>/sword`), or a denom with a supply of one for a unique item.
Prices are in any coin or token the chain allows.

```
go get github.com/IT-Kamianets/blockchain-market
```

Built on Cosmos SDK v0.55 and [blockchain-core](https://github.com/IT-Kamianets/blockchain-core)
v0.2.0; the built program needs the
[replace block](https://github.com/IT-Kamianets/blockchain-core#the-replace-block).

The module leaves two product decisions open on purpose: what items are and
what fees cost. See [docs/decisions/0001-decision-neutral-market.md](docs/decisions/0001-decision-neutral-market.md).

## How a sale works

1. The seller creates a listing: an amount of an item denom and a price per
   base unit. The items move into the module account at once.
2. A buyer buys any quantity up to what is left. The buyer pays
   `price_per_unit x quantity`; the fee (`fee_bps` of it, rounded down) goes to
   the fee recipient, the rest to the seller, and the items move from escrow to
   the buyer. A listing that sells out is closed.
3. The seller cancels at any time and gets the rest back. With
   `max_listing_duration` set, the end blocker returns the items of expired
   listings.

## Messages

| Message | Signer | |
|---|---|---|
| `MsgCreateListing{seller, item, price_per_unit}` | seller | Positive item and price, different denoms, the price denom allowed. Returns the id. |
| `MsgBuy{buyer, listing_id, quantity}` | buyer | Not the seller; quantity from 1 to what is left. Returns `paid` and `fee`. |
| `MsgCancelListing{seller, listing_id}` | seller | Returns the items in escrow. |
| `MsgUpdateParams{authority, params}` | governance | See below. |

## Parameters

| Parameter | Default | |
|---|---|---|
| `fee_bps` | 0 | Fee in basis points of the price (100 = 1%), at most 1000. |
| `fee_recipient` | empty | Empty: the fee collector module account (paid out by x/distribution like transaction fees). Otherwise an address that may receive funds. |
| `allowed_price_denoms` | empty | Empty: any denom. Checked when a listing is created. |
| `max_listing_duration` | 0s | 0: listings do not expire. Set when a listing is created. |

In a chain built from the
[Sovereign chain constructor](https://github.com/IT-Kamianets/blockchain-constructor-chain),
set them in `chain.yaml`:

```yaml
modules:
  market:
    fee_bps: 250
    allowed_price_denoms: [uwcoin]
```

## Queries

| Query | REST |
|---|---|
| `Params` | `GET /itkamianets/market/v1/params` |
| `Listing{id}` | `GET /itkamianets/market/v1/listings/{id}` |
| `Listings{seller, denom}` (paginated; both filters optional) | `GET /itkamianets/market/v1/listings?seller=...&denom=...` |

## CLI

```
demod tx market create-listing 10factory/demo1.../sword 5000udemo --from alice
demod tx market buy 1 3 --from bob
demod tx market cancel-listing 1 --from alice
demod query market listings --seller demo1...
demod query market listing 1
```

## Events

`market_listing_created` (`listing`, `seller`, `denom`, `amount`, `price_per_unit`,
`expires_at`), `market_buy` (`listing`, `buyer`, `seller`, `amount`, `paid`,
`fee`, `remaining`), `market_listing_cancelled` and `market_listing_expired`
(`listing`, `seller`, `amount` returned), `market_params_updated` (`fee_bps`).

## Adding it to a chain

```go
import (
	_ "github.com/IT-Kamianets/blockchain-market/x/market/module"
	markettypes "github.com/IT-Kamianets/blockchain-market/x/market/types"
)

// moduleAccPerms: the module account only holds escrow, no permissions.
{Account: markettypes.ModuleName},
// blocked addresses of the bank module:
markettypes.ModuleName,
// InitGenesis order and EndBlockers order:
markettypes.ModuleName,
// Modules:
{Name: markettypes.ModuleName, Config: appconfig.WrapAny(&markettypes.Module{})},
```

Block the module account in the bank module so nobody sends coins to it
outside a listing. The chain needs the auth module's fee collector account
(every Cosmos SDK chain has it) for the default fee recipient.

## Design notes

- Listings are indexed by seller and by item denom, so filtered queries walk
  only the matching listings. Expiries are a queue ordered by time; the end
  blocker returns at most 200 listings per block and continues in the next.
- The escrow invariant (`keeper.EscrowInvariant`, `Keeper.CheckEscrow`) checks
  that the module account holds exactly the items of the open listings.
- Integer arithmetic only. A listing whose whole price would not fit in 256
  bits is rejected; fees round down, in the seller's favour.

## Development

```
make vet test     # go vet, go test -race (on blockchain-testing, includes a network)
make proto-gen    # needs buf
```

## License

MIT
