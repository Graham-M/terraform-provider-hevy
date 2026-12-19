package provider

import (
	"sort"
	"strings"
)

// levenshtein is the edit distance between a and b, in runes.
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// closestTitles returns up to n distinct titles nearest to query by
// case-insensitive edit distance, nearest first (ties broken alphabetically,
// so the result is deterministic).
func closestTitles(query string, titles []string, n int) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	type scored struct {
		title string
		dist  int
	}
	seen := map[string]bool{}
	var all []scored
	for _, t := range titles {
		if seen[t] {
			continue
		}
		seen[t] = true
		all = append(all, scored{t, levenshtein(q, strings.ToLower(t))})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].dist != all[j].dist {
			return all[i].dist < all[j].dist
		}
		return all[i].title < all[j].title
	})
	if len(all) > n {
		all = all[:n]
	}
	out := make([]string, len(all))
	for i, s := range all {
		out[i] = s.title
	}
	return out
}
