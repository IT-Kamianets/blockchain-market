package keeper

import (
	"context"
	"strconv"
	"time"

	errorsmod "cosmossdk.io/errors"
	"github.com/IT-Kamianets/blockchain-core/conventions"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

type msgServer struct{ Keeper }

// NewMsgServerImpl returns the transaction service of the module.
func NewMsgServerImpl(k Keeper) types.MsgServer { return &msgServer{Keeper: k} }

var _ types.MsgServer = msgServer{}

func (k msgServer) UpdateParams(ctx context.Context, msg *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	bz, err := k.addressCodec.StringToBytes(msg.Authority)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrInvalidAddress, "authority: %v", err)
	}
	if string(bz) != string(k.authority) {
		expected, _ := k.addressCodec.BytesToString(k.authority)
		return nil, errorsmod.Wrapf(types.ErrInvalidSigner, "expected %s, got %s", expected, msg.Authority)
	}
	if err := msg.Params.Validate(); err != nil {
		return nil, err
	}
	if msg.Params.FeeRecipient != "" {
		to, err := k.addressCodec.StringToBytes(msg.Params.FeeRecipient)
		if err != nil {
			return nil, errorsmod.Wrapf(types.ErrInvalidParams, "fee_recipient: %v", err)
		}
		if k.bank.BlockedAddr(to) {
			return nil, errorsmod.Wrapf(types.ErrInvalidParams, "fee_recipient %s may not receive funds", msg.Params.FeeRecipient)
		}
	}
	if err := k.Params.Set(ctx, msg.Params); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeParamsUpdated,
		sdk.NewAttribute(types.AttributeKeyFeeBps, strconv.FormatUint(uint64(msg.Params.FeeBps), 10)),
	))
	return &types.MsgUpdateParamsResponse{}, nil
}

func (k msgServer) CreateListing(ctx context.Context, msg *types.MsgCreateListing) (*types.MsgCreateListingResponse, error) {
	seller, err := k.addressCodec.StringToBytes(msg.Seller)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrInvalidAddress, "seller: %v", err)
	}
	if err := types.ValidateListingTerms(msg.Item, msg.PricePerUnit); err != nil {
		return nil, err
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, err
	}
	if !params.PriceDenomAllowed(msg.PricePerUnit.Denom) {
		return nil, errorsmod.Wrapf(types.ErrPriceDenom, "%s is not one of %v", msg.PricePerUnit.Denom, params.AllowedPriceDenoms)
	}
	if err := k.bank.SendCoinsFromAccountToModule(ctx, seller, types.ModuleName, sdk.NewCoins(msg.Item)); err != nil {
		return nil, errorsmod.Wrap(err, "cannot move the items to the market escrow")
	}
	id, err := k.NextID.Next(ctx)
	if err != nil {
		return nil, err
	}
	t := now(ctx)
	l := types.Listing{
		Id:           id,
		Seller:       msg.Seller,
		Item:         msg.Item,
		PricePerUnit: msg.PricePerUnit,
		CreatedAt:    t,
		ExpiresAt:    params.ExpiryTime(t),
	}
	if err := k.setListing(ctx, l); err != nil {
		return nil, err
	}
	expires := ""
	if l.ExpiresAt != nil {
		expires = l.ExpiresAt.UTC().Format(time.RFC3339)
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeListingCreated,
		sdk.NewAttribute(types.AttributeKeyListing, strconv.FormatUint(id, 10)),
		sdk.NewAttribute(types.AttributeKeySeller, msg.Seller),
		sdk.NewAttribute(conventions.AttributeKeyDenom, msg.Item.Denom),
		sdk.NewAttribute(conventions.AttributeKeyAmount, msg.Item.String()),
		sdk.NewAttribute(types.AttributeKeyPrice, msg.PricePerUnit.String()),
		sdk.NewAttribute(types.AttributeKeyExpiresAt, expires),
	))
	return &types.MsgCreateListingResponse{Id: id}, nil
}

func (k msgServer) CancelListing(ctx context.Context, msg *types.MsgCancelListing) (*types.MsgCancelListingResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Seller); err != nil {
		return nil, errorsmod.Wrapf(types.ErrInvalidAddress, "seller: %v", err)
	}
	l, err := k.GetListing(ctx, msg.ListingId)
	if err != nil {
		return nil, err
	}
	if l.Seller != msg.Seller {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized, "%s is not the seller of listing %d", msg.Seller, l.Id)
	}
	if err := k.close(ctx, l, types.EventTypeListingCancelled); err != nil {
		return nil, err
	}
	return &types.MsgCancelListingResponse{Returned: l.Item}, nil
}

func (k msgServer) Buy(ctx context.Context, msg *types.MsgBuy) (*types.MsgBuyResponse, error) {
	buyer, err := k.addressCodec.StringToBytes(msg.Buyer)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrInvalidAddress, "buyer: %v", err)
	}
	l, err := k.GetListing(ctx, msg.ListingId)
	if err != nil {
		return nil, err
	}
	if l.Seller == msg.Buyer {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized, "the seller cannot buy listing %d; cancel it instead", l.Id)
	}
	if msg.Quantity.IsNil() || !msg.Quantity.IsPositive() {
		return nil, errorsmod.Wrap(types.ErrInvalidQuantity, "quantity must be positive")
	}
	if msg.Quantity.GT(l.Item.Amount) {
		return nil, errorsmod.Wrapf(types.ErrInvalidQuantity, "listing %d has %s left", l.Id, l.Item.Amount)
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, err
	}
	total, err := l.Total(msg.Quantity)
	if err != nil {
		return nil, err
	}
	feeAmount, err := params.Fee(total.Amount)
	if err != nil {
		return nil, err
	}
	fee := sdk.NewCoin(total.Denom, feeAmount)
	seller, err := k.addressCodec.StringToBytes(l.Seller)
	if err != nil {
		return nil, err
	}
	if proceeds := total.Sub(fee); proceeds.IsPositive() {
		if err := k.bank.SendCoins(ctx, buyer, seller, sdk.NewCoins(proceeds)); err != nil {
			return nil, errorsmod.Wrap(err, "cannot pay the seller")
		}
	}
	if err := k.payFee(ctx, buyer, fee, params); err != nil {
		return nil, errorsmod.Wrap(err, "cannot pay the fee")
	}
	bought := sdk.NewCoin(l.Item.Denom, msg.Quantity)
	if err := k.bank.SendCoinsFromModuleToAccount(ctx, types.ModuleName, buyer, sdk.NewCoins(bought)); err != nil {
		return nil, err
	}
	l = subtract(l, msg.Quantity)
	if l.Item.Amount.IsZero() {
		err = k.removeListing(ctx, l)
	} else {
		err = k.Listings.Set(ctx, l.Id, l)
	}
	if err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeBuy,
		sdk.NewAttribute(types.AttributeKeyListing, strconv.FormatUint(l.Id, 10)),
		sdk.NewAttribute(types.AttributeKeyBuyer, msg.Buyer),
		sdk.NewAttribute(types.AttributeKeySeller, l.Seller),
		sdk.NewAttribute(conventions.AttributeKeyAmount, bought.String()),
		sdk.NewAttribute(types.AttributeKeyPaid, total.String()),
		sdk.NewAttribute(types.AttributeKeyFee, fee.String()),
		sdk.NewAttribute(types.AttributeKeyRemaining, l.Item.Amount.String()),
	))
	return &types.MsgBuyResponse{Paid: total, Fee: fee}, nil
}
