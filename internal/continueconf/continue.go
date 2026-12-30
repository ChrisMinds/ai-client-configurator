package continueconf

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
)

const (
	// Without roles an entry is only listed in Continue's UI; chat/edit/apply
	// is what makes it usable in conversations and code edits.
	entryNamePrefix = "AI Client "
	configName      = "AI Client"
)

var entryRoles = []string{"chat", "edit", "apply"}

func ConfigPathFromDir(dir string) string {
	return filepath.Join(dir, "config.yaml")
}

func DefaultConfigPath() string {
	return ConfigPathFromDir(adapter.ExpandPath(`%USERPROFILE%\.continue`))
}

func Inspect(path string, endpoint adapter.Endpoint) adapter.InspectResult {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法读取"}
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	models, _ := cfg["models"].([]any)
	for _, item := range models {
		entry, _ := item.(map[string]any)
		base, _ := entry["apiBase"].(string)
		if endpoint.MatchesURL(base) {
			return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
		}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path    string
	Backup  string
	Action  string // created, appended, updated
	Updated int
	Added   int
}

// Apply adds or updates one model entry in ~/.continue/config.yaml using
// yaml.Node round-trips so existing comments survive the edit.
func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	return ApplyMany(dir, []adapter.Spec{spec}, maxBackups)
}

// ApplyMany upserts several model entries in one transaction with a single
// backup and atomic write. Entries are matched by apiBase + model so several
// models can share the same endpoint.
func ApplyMany(dir string, specs []adapter.Spec, maxBackups int) (ApplyResult, error) {
	if len(specs) == 0 {
		return ApplyResult{}, errors.New("至少需要一个模型")
	}
	for _, spec := range specs {
		if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
			return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
		}
	}
	path := ConfigPathFromDir(dir)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	action := "created"
	updatedCount, addedCount := 0, len(specs)
	var doc yaml.Node
	if os.IsNotExist(err) || len(bytes.TrimSpace(data)) == 0 {
		doc = *newSkeleton(specs)
	} else {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return ApplyResult{}, err
		}
		if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			return ApplyResult{}, errors.New("config.yaml 顶层不是映射，未修改")
		}
		root := doc.Content[0]
		action, updatedCount, addedCount, err = upsertModelEntries(root, specs)
		if err != nil {
			return ApplyResult{}, err
		}
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(path, out, 0600); err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{Path: path, Backup: backup, Action: action, Updated: updatedCount, Added: addedCount}, nil
}

func newSkeleton(specs []adapter.Spec) *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendPair(root, "name", configName)
	appendPair(root, "version", "0.0.1")
	appendPair(root, "schema", "v1")
	models := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, spec := range specs {
		models.Content = append(models.Content, entryNode(spec))
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "models"}, models)
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
}

// entryMatchesSpec treats an existing entry as the same model when its model ID
// matches regardless of address (the user already added this model, possibly
// on an older gateway URL), or when the same gateway address carries a
// normalized-equal model/name (e.g. a manual "GPT 6.3 Astra" entry). Entries
// belonging to other providers are left untouched.
func entryMatchesSpec(item *yaml.Node, spec adapter.Spec) bool {
	provider := scalarValue(item, "provider")
	if provider != "" && !strings.EqualFold(provider, "openai") {
		return false
	}
	model := scalarValue(item, "model")
	name := scalarValue(item, "name")
	if strings.EqualFold(strings.TrimSpace(model), strings.TrimSpace(spec.ModelID)) {
		return true
	}
	if !spec.Endpoint.MatchesURL(scalarValue(item, "apiBase")) {
		return false
	}
	return adapter.SameModelIdentity(model, spec.ModelID) || adapter.SameModelIdentity(name, spec.ModelID)
}

func upsertModelEntries(root *yaml.Node, specs []adapter.Spec) (string, int, int, error) {
	models := mappingValue(root, "models")
	if models == nil {
		models = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "models"}, models)
	}
	if models.Kind != yaml.SequenceNode {
		return "", 0, 0, fmt.Errorf("models 字段不是列表，未修改")
	}
	updatedCount, addedCount := 0, 0
	for _, spec := range specs {
		matches := make([]int, 0, 1)
		for i, item := range models.Content {
			if item.Kind == yaml.MappingNode && entryMatchesSpec(item, spec) {
				matches = append(matches, i)
			}
		}
		if len(matches) > 0 {
			target := models.Content[matches[0]]
			if len(matches) > 1 {
				drop := make(map[int]bool, len(matches)-1)
				for _, idx := range matches[1:] {
					drop[idx] = true
				}
				kept := make([]*yaml.Node, 0, len(models.Content))
				for i, item := range models.Content {
					if drop[i] {
						continue
					}
					kept = append(kept, item)
				}
				models.Content = kept
			}
			setScalar(target, "name", entryNamePrefix+spec.ModelID)
			setScalar(target, "model", spec.ModelID)
			setScalar(target, "apiBase", spec.Endpoint.BaseV1)
			setScalar(target, "apiKey", spec.APIKey)
			if spec.MaxTokens > 0 {
				setMaxTokens(target, spec.MaxTokens)
			}
			updatedCount++
			continue
		}
		models.Content = append(models.Content, entryNode(spec))
		addedCount++
	}
	if addedCount > 0 {
		return "appended", updatedCount, addedCount, nil
	}
	if updatedCount > 0 {
		return "updated", updatedCount, addedCount, nil
	}
	return "appended", updatedCount, addedCount, nil
}

func entryNode(spec adapter.Spec) *yaml.Node {
	entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	appendPair(entry, "name", entryNamePrefix+spec.ModelID)
	appendPair(entry, "provider", "openai")
	appendPair(entry, "model", spec.ModelID)
	appendPair(entry, "apiBase", spec.Endpoint.BaseV1)
	appendPair(entry, "apiKey", spec.APIKey)
	roles := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, role := range entryRoles {
		roles.Content = append(roles.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: role})
	}
	entry.Content = append(entry.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "roles"}, roles)
	if spec.MaxTokens > 0 {
		setMaxTokens(entry, spec.MaxTokens)
	}
	return entry
}

func setMaxTokens(entry *yaml.Node, maxTokens int) {
	options := mappingValue(entry, "defaultCompletionOptions")
	if options == nil || options.Kind != yaml.MappingNode {
		options = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for i := 0; i+1 < len(entry.Content); i += 2 {
			if entry.Content[i].Value == "defaultCompletionOptions" {
				entry.Content[i+1] = options
				setIntScalar(options, "maxTokens", maxTokens)
				return
			}
		}
		entry.Content = append(entry.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "defaultCompletionOptions"},
			options)
	}
	setIntScalar(options, "maxTokens", maxTokens)
}

func setIntScalar(root *yaml.Node, key string, value int) {
	text := strconv.Itoa(value)
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			node := root.Content[i+1]
			node.Value = text
			node.Kind = yaml.ScalarNode
			node.Tag = "!!int"
			node.Style = 0
			return
		}
	}
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: text},
	)
}

func mappingValue(root *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return root.Content[i+1]
		}
	}
	return nil
}

func scalarValue(root *yaml.Node, key string) string {
	node := mappingValue(root, key)
	if node == nil {
		return ""
	}
	return node.Value
}

func appendPair(root *yaml.Node, key, value string) {
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}

func setScalar(root *yaml.Node, key, value string) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			node := root.Content[i+1]
			node.Value = value
			node.Kind = yaml.ScalarNode
			node.Tag = "!!str"
			node.Style = 0
			return
		}
	}
	appendPair(root, key, value)
}