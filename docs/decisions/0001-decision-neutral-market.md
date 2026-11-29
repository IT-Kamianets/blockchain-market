# 1. A market that does not decide what items are or what fees cost

Date: 2026-11-29. Status: accepted.

## Context

wCoin requirement R10 asks for a player-to-player marketplace: list an item
for a price, buy through escrow, cancel, with a fee. Two owner decisions are
still open:

- **D9, items**: which games put items on chain, whether items are fungible
  (one token per item type, made with blockchain-token) or unique (an NFT
  module), and who may create them.
- **D11, fees**: the gas price, the marketplace fee and who receives fees.

The module is needed before those decisions, so the wCoin chain can add it as
soon as they are made, and other chains can use it with their own answers.

## Decision

The module holds bank coins only and makes both decisions parameters.

**Items are any bank denom.** A listing escrows an amount of one denom in the
module account. This covers both answers to D9 without code changes:

- fungible items: a blockchain-token denom such as `factory/<game>/sword`,
  listed and bought in any quantity, partial buys included;
- unique items: a denom with a supply of one (blockchain-token with
  `max_supply` 1, or any module that represents an item as a bank denom),
  listed with an amount of one.

The module never mints, burns or names items. Which denoms count as items, and
which games may create them, stays with the token module and its creator rules
(D10). A later NFT module that keeps items outside the bank module would need
an adapter or a second listing kind; that is a new decision record when it
happens.

**Prices are per base unit of the item** in one price denom that differs from
the item denom. Integer arithmetic only; a price that does not fit in 256 bits
for the whole listing is rejected at listing time.

**Fees are parameters**, changed by governance:

| Parameter | Default | Meaning |
|---|---|---|
| `fee_bps` | 0 | Fee in basis points of the price, at most 1000 (10%). Rounded down. Taken from the buyer's payment, so the seller receives the price minus the fee. |
| `fee_recipient` | empty | Empty sends fees to the fee collector module account, the same account transaction fees go to: x/distribution pays it to stakers, with the community tax to the community pool. An address sends fees there instead (a treasury, a multisig, an x/group policy). |
| `allowed_price_denoms` | empty | Empty allows any denom. A chain that wants prices in its native coin only sets `[u<coin>]`. |
| `max_listing_duration` | 0 | Zero means listings do not expire. Otherwise new listings expire after it and the end blocker returns the items. |

Why the fee collector by default and not a burn or the community pool: the
fee collector needs no extra keeper (only the bank module), behaves like any
other fee on a Cosmos chain, and is what an owner who has not decided yet
would expect. Burning needs a burner permission on the module account, and
funding the community pool directly needs the distribution keeper; both stay
possible later as a new `fee_recipient` mode without a state migration.

The fee in effect at the time of the purchase applies, so a fee change
affects open listings. The price denom rule applies at listing time only, so
narrowing `allowed_price_denoms` does not freeze open listings.

## How D9 and D11 plug in

For wCoin, once the owner decides:

1. D9 decides the item denoms: blockchain-token denoms created by the games
   (optionally limited with token's `creator_role` through blockchain-identity),
   or supply-one denoms for unique items. No market change is needed.
2. D11 goes into the wCoin `chain.yaml` as module parameters, for example:

   ```yaml
   modules:
     market:
       fee_bps: 250                  # 2.5%
       fee_recipient: wcoin1...      # or leave empty for the fee collector
       allowed_price_denoms: [uwcoin]
       max_listing_duration: 2592000s # 30 days
   ```

3. After launch, governance changes them with `MsgUpdateParams`.

## Consequences

- One module serves fungible and unique items, and any chain's fee policy.
- The module account must be a blocked address in the bank module, so coins
  cannot be sent to it outside a listing; the escrow invariant (module
  balance equals the open listings) depends on it.
- No order book, offers, auctions or royalties. They can come later as new
  messages on the same escrow.
