package task

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// SkillMetadata reads only the display fields, never the instruction body.
func SkillMetadata(raw, fallbackName string) (name, desc string) {
	name = fallbackName
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return name, desc
	}
	rest := norm[4:]
	idx := strings.Index(rest, "\n---")
	if idx == -1 {
		return name, desc
	}
	var fm struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if yaml.Unmarshal([]byte(rest[:idx]), &fm) == nil {
		if strings.TrimSpace(fm.Name) != "" {
			name = strings.TrimSpace(fm.Name)
		}
		desc = strings.TrimSpace(fm.Description)
	}
	return name, desc
}
