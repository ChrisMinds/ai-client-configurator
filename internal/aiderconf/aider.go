package aiderconf

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
)

const (
	// Aider requires the openai/ prefix for third-party OpenAI-compatible
	// endpoints; without it the model name goes to the wrong client class.
	ModelPrefix = "openai/"

	managedSettingsFile = ".aider.aicc.model.settings.yml"
	managedSettingsKey  = "model-settings-file"
)

type extraParamsSetting struct {
	Name        string         `yaml:"name"`
	ExtraParams map[string]int `yaml:"extra_params"`
}

func ConfigPathFromDir(dir string) string {
	return filepath.Join(dir, ".aider.conf.yml")
}

// DefaultConfigPath targets the home-directory copy, which is the last entry
// of aider's own search order and the one the configurator manages.
func DefaultConfigPath() string {
	return ConfigPathFromDir(adapter.ExpandPath(`%USERPROFILE%`))
}

func Inspect(path string, endpoint adapter.Endpoint) adapter.InspectResult {
	doc, _, err := loadDocument(path)
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	root, err := rootMapping(doc)
	if err != nil {
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件顶层不是映射"}
	}
	if endpoint.MatchesURL(getScalar(root, "openai-api-base")) {
		return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path   string
	Backup string
	Action string // created, updated
}

// Apply writes the endpoint keys into ~/.aider.conf.yml using yaml.Node
// round-trips so existing comments survive the edit.
func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
		return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
	}
	path := ConfigPathFromDir(dir)
	doc, existed, err := loadDocument(path)
	if err != nil {
		return ApplyResult{}, err
	}
	root, err := rootMapping(doc)
	if err != nil {
		return ApplyResult{}, err
	}

	// A different base URL means the user already pointed Aider somewhere
	// else; rewriting it silently could break their setup.
	if current := getScalar(root, "openai-api-base"); current != "" && !spec.Endpoint.MatchesURL(current) {
		return ApplyResult{}, fmt.Errorf("已设置 openai-api-base=%s，未覆盖", current)
	}
	hadOwn := spec.Endpoint.MatchesURL(getScalar(root, "openai-api-base"))

	var settingsPath string
	if spec.MaxTokens > 0 {
		settingsPath = filepath.Join(dir, managedSettingsFile)
		if current := getScalar(root, managedSettingsKey); current != "" && !samePath(current, settingsPath) {
			return ApplyResult{}, fmt.Errorf("已设置 %s=%s，未覆盖", managedSettingsKey, current)
		}
	}

	setScalar(root, "model", ModelPrefix+spec.ModelID)
	setScalar(root, "openai-api-base", spec.Endpoint.BaseV1)
	setScalar(root, "openai-api-key", spec.APIKey)
	if spec.MaxTokens > 0 {
		setScalar(root, managedSettingsKey, settingsPath)
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	if spec.MaxTokens > 0 {
		settingsData, err := yaml.Marshal([]extraParamsSetting{{
			Name:        "aider/extra_params",
			ExtraParams: map[string]int{"max_tokens": spec.MaxTokens},
		}})
		if err != nil {
			return ApplyResult{}, err
		}
		if err := filetx.AtomicWrite(settingsPath, settingsData, 0600); err != nil {
			return ApplyResult{}, err
		}
	}
	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(path, data, 0600); err != nil {
		return ApplyResult{}, err
	}
	action := "created"
	if hadOwn {
		action = "updated"
	} else if existed {
		action = "appended"
	}
	return ApplyResult{Path: path, Backup: backup, Action: action}, nil
}

func loadDocument(path string) (*yaml.Node, bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		doc := &yaml.Node{Kind: yaml.DocumentNode}
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
		return doc, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		doc := &yaml.Node{Kind: yaml.DocumentNode}
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
		return doc, false, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	if len(doc.Content) == 0 {
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
		return &doc, true, nil
	}
	return &doc, true, nil
}

func rootMapping(doc *yaml.Node) (*yaml.Node, error) {
	if len(doc.Content) == 0 {
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Content = []*yaml.Node{node}
		return node, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("配置文件顶层不是映射，未修改")
	}
	if root.Tag == "" {
		root.Tag = "!!map"
	}
	return root, nil
}

func getScalar(root *yaml.Node, key string) string {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return root.Content[i+1].Value
		}
	}
	return ""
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
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
