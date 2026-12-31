package ast

import "sort"

// Sorted lists a table's entries by name. Go randomises map order, and IDs, constants and instructions handed out while walking a table must be the same in every compile of the same sources.
func Sorted[V any](entries map[string]V) []V {
	names := SortedNames(entries)
	values := make([]V, len(names))
	for i, name := range names {
		values[i] = entries[name]
	}
	return values
}

// SortedNames lists a table's names in order.
func SortedNames[V any](entries map[string]V) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
