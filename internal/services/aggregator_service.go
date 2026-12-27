// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

// AggregatorService keeps the time of the last read of each aggregator, so that a search reads an aggregator no more
// often than its terms ask.
type AggregatorService struct {
	repository aggregatorRepository
}

func NewAggregatorService(repository aggregatorRepository) *AggregatorService {
	return &AggregatorService{repository: repository}
}

// LastFetch tells when the aggregator was last read without an error, and if that read is within its minimum interval.
func (s *AggregatorService) LastFetch(
	ctx context.Context, aggregator domain.Aggregator,
) (domain.AggregatorFetch, error) {
	return s.repository.LastFetch(ctx, aggregator.Name, aggregator.MinInterval)
}

func (s *AggregatorService) MarkFetched(ctx context.Context, aggregator domain.Aggregator) error {
	return s.repository.MarkFetched(ctx, aggregator.Name)
}
