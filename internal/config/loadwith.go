package config

import (
	"fmt"
	"slices"
	"strings"
)

// resolveLoadWith replaces the names in every loadWith list with real model
// IDs, each once.
func (c *Config) resolveLoadWith() error {
	for modelID, model := range c.Models {
		var companions []string
		for _, name := range model.LoadWith {
			real, found := c.RealModelName(strings.TrimSpace(name))
			if !found {
				return fmt.Errorf("models.%s.loadWith references unknown model %q", modelID, name)
			}
			if real == modelID {
				return fmt.Errorf("models.%s.loadWith cannot name the model itself", modelID)
			}
			if !slices.Contains(companions, real) {
				companions = append(companions, real)
			}
		}
		model.LoadWith = companions
		c.Models[modelID] = model
	}
	return nil
}
