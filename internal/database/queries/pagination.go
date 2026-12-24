package queries

import (
	"strconv"
	"strings"
)

// appendPaginationClause appends SQLite-safe LIMIT and OFFSET clauses.
// If offset > 0 without a positive limit, SQLite requires LIMIT -1 before OFFSET.
func appendPaginationClause(query *string, args *[]interface{}, limit, offset int) {
	if limit > 0 {
		*query += ` LIMIT ?`
		*args = append(*args, limit)
		if offset > 0 {
			*query += ` OFFSET ?`
			*args = append(*args, offset)
		}
		return
	}
	if offset > 0 {
		*query += ` LIMIT -1 OFFSET ?`
		*args = append(*args, offset)
	}
}

// ParseCSVInt64 parses positive comma-separated int64 values, ignoring empty/invalid entries.
func ParseCSVInt64(raw string) []int64 {
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// ParseCSVStrings parses trimmed non-empty comma-separated string tokens.
func ParseCSVStrings(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func sqlInPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}
