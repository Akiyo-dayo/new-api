package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
)

func TestFilterModelStatsByPricingExcludesHiddenModelsWithoutMutatingSource(t *testing.T) {
	rate := 98.5
	source := map[string]service.ModelSquareStat{
		"public-model":  {PopularityRank: 1, SuccessRate: &rate},
		"private-model": {PopularityRank: 2, SuccessRate: &rate},
		"delisted":      {PopularityRank: 3, SuccessRate: nil},
	}
	visible := []model.Pricing{
		{ModelName: "public-model"},
		{ModelName: "no-traffic-model"},
	}

	got := filterModelStatsByPricing(source, visible)
	assert.Equal(t, map[string]service.ModelSquareStat{
		"public-model": {PopularityRank: 1, SuccessRate: &rate},
	}, got)
	assert.Len(t, source, 3, "shared stats snapshot must not be mutated")
	assert.Empty(t, filterModelStatsByPricing(source, nil))
}
