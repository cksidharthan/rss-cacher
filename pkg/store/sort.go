package store

import (
	"slices"
	"strings"
)

func sortSources(sources []Source, categoryOrder func(string) int) {
	slices.SortFunc(sources, func(a, b Source) int {
		if c := categoryOrder(a.Category) - categoryOrder(b.Category); c != 0 {
			return c
		}

		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}
