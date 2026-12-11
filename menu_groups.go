package larakit

import (
	"errors"
	"fmt"
	"slices"
)

// checkMenuGroups refuses a heading of MenuGroups that is empty, listed twice or under which nothing is, so that a
// typo doesn't pass unseen.
func (p *Panel) checkMenuGroups() error {
	used := map[string]bool{}
	for _, s := range p.screens {
		used[s.menuGroup()] = true
	}
	for _, page := range p.Pages {
		used[page.group] = true
	}
	for _, plugin := range p.Plugins {
		for _, page := range plugin.Pages {
			used[page.group] = true
		}
	}
	for i, heading := range p.MenuGroups {
		switch {
		case heading == "":
			return errors.New("larakit: Panel.MenuGroups lists an empty heading")
		case slices.Contains(p.MenuGroups[:i], heading):
			return fmt.Errorf("larakit: Panel.MenuGroups lists %q twice", heading)
		case !used[heading]:
			return fmt.Errorf("larakit: Panel.MenuGroups lists %q, which no screen or page has as its group", heading)
		}
	}
	return nil
}

// orderMenu puts the entries of the menu in the order of their groups: those without a group, then the groups of
// order, then the other groups in the order of their first entry. Within a group the entries keep their order.
func orderMenu(menu []map[string]any, order []string) []map[string]any {
	if len(order) == 0 {
		return menu
	}
	rank := map[string]int{"": 0}
	for i, heading := range order {
		rank[heading] = 1 + i
	}
	for _, entry := range menu {
		heading, _ := entry["group"].(string)
		if _, ok := rank[heading]; !ok {
			rank[heading] = len(rank)
		}
	}
	ordered := slices.Clone(menu)
	slices.SortStableFunc(ordered, func(a, b map[string]any) int {
		ga, _ := a["group"].(string)
		gb, _ := b["group"].(string)
		return rank[ga] - rank[gb]
	})
	return ordered
}
