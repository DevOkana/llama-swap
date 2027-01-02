package config

import "fmt"

func (c *Config) resolveLoadTogether(groups map[string]GroupConfig) error {
	owner := map[string]string{}
	for groupID, group := range groups {
		if !group.LoadTogether {
			continue
		}
		if group.Swap {
			return fmt.Errorf("group %s: loadTogether needs swap: false, since swap runs one member at a time", groupID)
		}
		for _, member := range group.Members {
			if _, found := c.Models[member]; !found {
				return fmt.Errorf("model member %s in group %s is not a defined model ID", member, groupID)
			}
			if other, found := owner[member]; found {
				return fmt.Errorf("model member %s is used more than once in loadTogether groups: %s and %s", member, other, groupID)
			}
			owner[member] = groupID
			if c.LoadTogether == nil {
				c.LoadTogether = map[string][]string{}
			}
			c.LoadTogether[member] = group.Members
		}
	}
	return nil
}
