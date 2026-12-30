package pageauto

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTraeRecipesCoverVerifiedVersions(t *testing.T) {
	require.True(t, Supports("trae-ide", "3.6.38"))
	require.True(t, Supports("trae-ide", "3.4.46"))
	require.True(t, Supports("trae-ide", "v3.6.38"))
	require.False(t, Supports("trae-ide", "3.7.0"))
	require.False(t, Supports("trae-ide", ""))
	require.ElementsMatch(t, []string{"3.4.46", "3.6.38"}, SupportedVersions("trae-ide"))

	plan, ok := PlanFor("trae-ide", "3.6.38")
	require.True(t, ok)
	require.Equal(t, "3.6.38", plan.RecipeName)
	require.Equal(t, "AI 客户端配置器 · {model_id}", plan.DisplayNameTemplate)
	require.Equal(t, []string{"open-settings", "open-models", "wait-models-page", "upsert-model"}, plan.Flow)
}

func TestRecipeInheritanceAndOverrides(t *testing.T) {
	set := &RecipeSet{
		ClientID: "demo",
		Steps: map[string]Step{
			"open":  {Action: "click-text", Text: "打开"},
			"fill":  {Action: "fill", Value: "{model_id}"},
			"check": {Action: "click-text", Text: "旧按钮"},
		},
		Recipes: map[string]Recipe{
			"base": {Flow: []string{"open", "fill", "check"}},
			"v1": {
				Versions: []string{"1.0.0"},
				Extends:  "base",
			},
			"v2": {
				Versions: []string{"2.0.0"},
				Extends:  "base",
				Overrides: map[string]Step{
					"check": {Action: "click-text", Text: "新按钮"},
				},
			},
		},
	}
	chain, err := resolveChain(set, "v2")
	require.NoError(t, err)
	require.Equal(t, []string{"base", "v2"}, chain)
	require.Equal(t, []string{"open", "fill", "check"}, resolveFlow(set, chain))

	steps := resolveSteps(set, chain)
	require.Equal(t, "打开", steps["open"].Text)
	require.Equal(t, "新按钮", steps["check"].Text)

	// The unchanged version inherits every step from the shared base.
	chainV1, err := resolveChain(set, "v1")
	require.NoError(t, err)
	stepsV1 := resolveSteps(set, chainV1)
	require.Equal(t, "旧按钮", stepsV1["check"].Text)
}

func TestRecipeCycleAndMissingParentRejected(t *testing.T) {
	cycle := &RecipeSet{Recipes: map[string]Recipe{
		"a": {Versions: []string{"1"}, Extends: "b"},
		"b": {Extends: "a"},
	}}
	_, err := resolveChain(cycle, "a")
	require.ErrorContains(t, err, "循环")

	missing := &RecipeSet{Recipes: map[string]Recipe{
		"a": {Versions: []string{"1"}, Extends: "nope"},
	}}
	_, err = resolveChain(missing, "a")
	require.ErrorContains(t, err, "不存在")
}

func TestRenderTemplateKeepsDisplayName(t *testing.T) {
	vars := map[string]string{"base_url": "https://example.com/v1", "model_id": "m-1"}
	name := renderTemplate("AI 客户端配置器 · {model_id}", vars)
	require.Equal(t, "AI 客户端配置器 · m-1", name)
	require.True(t, strings.Contains(name, "m-1"))
}

func TestRedactSecretsInPageText(t *testing.T) {
	require.Equal(t, "认证失败 sk-****", redactSecrets("认证失败 sk-abcdef123456"))
	require.Equal(t, "bad ak-**** key", redactSecrets("bad ak-123456789 key"))
	require.Equal(t, "普通错误信息", redactSecrets("普通错误信息"))
}
