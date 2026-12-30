package upstream

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSortModelsNaturalAscending(t *testing.T) {
	input := []string{"gpt-10", "gpt-5", "GPT-4", "claude-3-5-sonnet", "claude-opus-4-6"}
	require.Equal(t, []string{
		"claude-3-5-sonnet",
		"claude-opus-4-6",
		"GPT-4",
		"gpt-5",
		"gpt-10",
	}, SortModels(input, ""))
}

func TestSortModelsDescending(t *testing.T) {
	input := []string{"gpt-4", "gpt-10", "gpt-5"}
	require.Equal(t, []string{"gpt-10", "gpt-5", "gpt-4"}, SortModels(input, SortNameDesc))
}

func TestSortModelsByFamilyGroupsAndSortsWithinGroup(t *testing.T) {
	input := []string{
		"gpt-5",
		"o3-mini",
		"claude-sonnet-4-6",
		"deepseek-v3",
		"gpt-4o-mini",
		"claude-opus-4-6",
		"deepseek-r1",
	}
	require.Equal(t, []string{
		"claude-opus-4-6",
		"claude-sonnet-4-6",
		"deepseek-r1",
		"deepseek-v3",
		"gpt-4o-mini",
		"gpt-5",
		"o3-mini",
	}, SortModels(input, SortFamily))
}

func TestSortModelsIsDeterministicAcrossGatewayOrders(t *testing.T) {
	models := []string{
		"claude-haiku-4-5",
		"gpt-5.1",
		"claude-fable-5-1",
		"gpt-4o",
		"claude-opus-5-6",
		"gemini-2.5-pro",
		"claude-haiku-4-5-20251001",
	}
	want := SortModels(models, SortNameAsc)
	orders := [][]string{
		{models[6], models[5], models[4], models[3], models[2], models[1], models[0]},
		{models[3], models[0], models[6], models[1], models[4], models[2], models[5]},
	}
	for _, order := range orders {
		require.Equal(t, want, SortModels(order, SortNameAsc))
	}
}

func TestNormalizeSortMode(t *testing.T) {
	require.Equal(t, SortNameAsc, NormalizeSortMode(""))
	require.Equal(t, SortNameAsc, NormalizeSortMode("unknown"))
	require.Equal(t, SortNameDesc, NormalizeSortMode(SortNameDesc))
	require.Equal(t, SortFamily, NormalizeSortMode(SortFamily))
}

func TestModelFamily(t *testing.T) {
	cases := map[string]string{
		"claude-opus-4-6":        "claude-opus",
		"claude-3-5-sonnet":      "claude",
		"gpt-5.1":                "gpt",
		"gpt-4o-mini":            "gpt",
		"deepseek-v3":            "deepseek",
		"qwen2.5-max":            "qwen",
		"o3-mini":                "o",
		"auto":                   "auto",
		"meta-llama/llama-3.3":   "meta-llama",
		"text-embedding-3-large": "text-embedding",
	}
	for id, want := range cases {
		require.Equal(t, want, modelFamily(id), id)
	}
}
