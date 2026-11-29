package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/IT-Kamianets/blockchain-market/x/market/types"
)

type queryServer struct{ k Keeper }

// NewQueryServerImpl returns the query service of the module.
func NewQueryServerImpl(k Keeper) types.QueryServer { return queryServer{k: k} }

var _ types.QueryServer = queryServer{}

func (q queryServer) Params(ctx context.Context, req *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	p, err := q.k.Params.Get(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &types.QueryParamsResponse{Params: p}, nil
}

func (q queryServer) Listing(ctx context.Context, req *types.QueryListingRequest) (*types.QueryListingResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	l, err := q.k.Listings.Get(ctx, req.Id)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "listing %d not found", req.Id)
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &types.QueryListingResponse{Listing: l}, nil
}

// Listings walks the seller index when a seller is given, else the denom
// index when a denom is given, else every listing. With both, the seller
// index is walked and filtered by denom.
func (q queryServer) Listings(ctx context.Context, req *types.QueryListingsRequest) (*types.QueryListingsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	var (
		ls   []types.Listing
		page *query.PageResponse
		err  error
	)
	switch {
	case req.Seller != "":
		var cache = map[uint64]types.Listing{}
		ls, page, err = query.CollectionFilteredPaginate(ctx, q.k.BySeller, req.Pagination,
			func(key collections.Pair[string, uint64], _ collections.NoValue) (bool, error) {
				l, err := q.k.Listings.Get(ctx, key.K2())
				if err != nil {
					return false, err
				}
				cache[l.Id] = l
				return req.Denom == "" || l.Item.Denom == req.Denom, nil
			},
			func(key collections.Pair[string, uint64], _ collections.NoValue) (types.Listing, error) {
				return cache[key.K2()], nil
			},
			query.WithCollectionPaginationPairPrefix[string, uint64](req.Seller))
	case req.Denom != "":
		ls, page, err = query.CollectionPaginate(ctx, q.k.ByDenom, req.Pagination,
			func(key collections.Pair[string, uint64], _ collections.NoValue) (types.Listing, error) {
				return q.k.Listings.Get(ctx, key.K2())
			},
			query.WithCollectionPaginationPairPrefix[string, uint64](req.Denom))
	default:
		ls, page, err = query.CollectionPaginate(ctx, q.k.Listings, req.Pagination,
			func(_ uint64, l types.Listing) (types.Listing, error) { return l, nil })
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if ls == nil {
		ls = []types.Listing{}
	}
	return &types.QueryListingsResponse{Listings: ls, Pagination: page}, nil
}
