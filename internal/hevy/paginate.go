package hevy

import (
	"context"
	"fmt"
)

// maxPages is a safety net against a server that reports an absurd page_count.
const maxPages = 10000

// Paginate collects every page of a "page / page_count" list endpoint.
// fetch returns the items of the given page (1-based) and the total number of
// pages the server reports.
func Paginate[T any](ctx context.Context, fetch func(ctx context.Context, page int) (items []T, pageCount int, err error)) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items, pageCount, err := fetch(ctx, page)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if page >= pageCount {
			return all, nil
		}
		if page >= maxPages {
			return nil, fmt.Errorf("hevy: giving up after %d pages (server reports %d)", page, pageCount)
		}
	}
}
