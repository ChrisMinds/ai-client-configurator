package pageauto

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

// RecipeSet describes declarative page-automation recipes for one client.
// Shared steps live in Steps; version-specific recipes reference them by ID
// and may extend a shared base recipe or override only the changed steps.
type RecipeSet struct {
	ClientID            string            `yaml:"client_id"`
	DisplayNameTemplate string            `yaml:"display_name_template"`
	Steps               map[string]Step   `yaml:"steps"`
	Recipes             map[string]Recipe `yaml:"recipes"`
}

type Recipe struct {
	Versions  []string          `yaml:"versions,omitempty"`
	Extends   string            `yaml:"extends,omitempty"`
	Flow      []string          `yaml:"flow,omitempty"`
	Overrides map[string]Step   `yaml:"overrides,omitempty"`
}

type Step struct {
	Action         string     `yaml:"action"`
	Selector       string     `yaml:"selector,omitempty"`
	Text           string     `yaml:"text,omitempty"`
	Exact          bool       `yaml:"exact,omitempty"`
	Value          string     `yaml:"value,omitempty"`
	NotWithin      string     `yaml:"not_within,omitempty"`
	TimeoutMS      int        `yaml:"timeout_ms,omitempty"`
	DelayMS        int        `yaml:"delay_ms,omitempty"`
	WaitEnabledMS  int        `yaml:"wait_enabled_ms,omitempty"`
	Until          string     `yaml:"until,omitempty"`
	RowSelector    string     `yaml:"row_selector,omitempty"`
	TextSelector   string     `yaml:"text_selector,omitempty"`
	TargetSelector string     `yaml:"target_selector,omitempty"`
	Exists         *Condition `yaml:"exists,omitempty"`
	Then           []string   `yaml:"then,omitempty"`
	Else           []string   `yaml:"else,omitempty"`
}

type Condition struct {
	Selector string `yaml:"selector"`
	Text     string `yaml:"text,omitempty"`
	Exact    bool   `yaml:"exact,omitempty"`
}

// Plan is a resolved recipe for one concrete client version.
type Plan struct {
	ClientID            string
	RecipeName          string
	DisplayNameTemplate string
	Flow                []string
	Steps               map[string]Step
}

//go:embed recipes/trae-ide.yaml
var traeRecipeYAML []byte

var (
	recipeOnce sync.Once
	recipeSets map[string]*RecipeSet
	recipeErr  error
)

func loadRecipeSets() {
	recipeSets = map[string]*RecipeSet{}
	var set RecipeSet
	if err := yaml.Unmarshal(traeRecipeYAML, &set); err != nil {
		recipeErr = fmt.Errorf("解析页面自动化配方失败：%w", err)
		return
	}
	if set.ClientID == "" {
		recipeErr = fmt.Errorf("页面自动化配方缺少 client_id")
		return
	}
	recipeSets[set.ClientID] = &set
}

// Supports reports whether the exact client version is registered in a recipe.
func Supports(clientID, version string) bool {
	_, ok := planFor(clientID, version)
	return ok
}

// SupportedVersions returns the registered versions for a client, sorted.
func SupportedVersions(clientID string) []string {
	recipeOnce.Do(loadRecipeSets)
	set, ok := recipeSets[clientID]
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range set.Recipes {
		for _, v := range r.Versions {
			v = normalizeVersion(v)
			if v != "" && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	sort.Strings(out)
	return out
}

// PlanFor returns the resolved recipe for the exact client version.
func PlanFor(clientID, version string) (Plan, bool) {
	return planFor(clientID, version)
}

func planFor(clientID, rawVersion string) (Plan, bool) {
	recipeOnce.Do(loadRecipeSets)
	if recipeErr != nil {
		return Plan{}, false
	}
	set, ok := recipeSets[clientID]
	if !ok {
		return Plan{}, false
	}
	version := normalizeVersion(rawVersion)
	if version == "" {
		return Plan{}, false
	}
	names := make([]string, 0, len(set.Recipes))
	for name := range set.Recipes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		r := set.Recipes[name]
		if !containsVersion(r.Versions, version) {
			continue
		}
		chain, err := resolveChain(set, name)
		if err != nil {
			return Plan{}, false
		}
		flow := resolveFlow(set, chain)
		if len(flow) == 0 {
			return Plan{}, false
		}
		steps := resolveSteps(set, chain)
		return Plan{
			ClientID:            set.ClientID,
			RecipeName:          name,
			DisplayNameTemplate: set.DisplayNameTemplate,
			Flow:                flow,
			Steps:               steps,
		}, true
	}
	return Plan{}, false
}

// resolveChain returns recipe names from the root ancestor to the leaf.
func resolveChain(set *RecipeSet, name string) ([]string, error) {
	var chain []string
	seen := map[string]bool{}
	current := name
	for current != "" {
		if seen[current] {
			return nil, fmt.Errorf("配方 %q 存在循环继承", name)
		}
		seen[current] = true
		r, ok := set.Recipes[current]
		if !ok {
			return nil, fmt.Errorf("配方 %q 继承的 %q 不存在", name, current)
		}
		chain = append([]string{current}, chain...)
		current = r.Extends
	}
	return chain, nil
}

// resolveFlow uses the nearest flow in the inheritance chain.
func resolveFlow(set *RecipeSet, chain []string) []string {
	for i := len(chain) - 1; i >= 0; i-- {
		if flow := set.Recipes[chain[i]].Flow; len(flow) > 0 {
			return flow
		}
	}
	return nil
}

// resolveSteps starts with the shared step library and applies overrides from
// root to leaf so a version recipe only overrides the steps that changed.
func resolveSteps(set *RecipeSet, chain []string) map[string]Step {
	steps := make(map[string]Step, len(set.Steps))
	for id, step := range set.Steps {
		steps[id] = step
	}
	for _, name := range chain {
		for id, step := range set.Recipes[name].Overrides {
			steps[id] = step
		}
	}
	return steps
}

func normalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

func containsVersion(list []string, version string) bool {
	for _, v := range list {
		if normalizeVersion(v) == version {
			return true
		}
	}
	return false
}
