package upstream

import (
	"sort"
	"strings"
	"unicode"
)

const (
	SortNameAsc  = "name_asc"
	SortNameDesc = "name_desc"
	SortFamily   = "family"
)

// NormalizeSortMode maps empty or unknown values to the default sort mode.
func NormalizeSortMode(mode string) string {
	switch mode {
	case SortNameDesc, SortFamily:
		return mode
	default:
		return SortNameAsc
	}
}

// SortModels returns a sorted copy of models. The ordering is deterministic
// regardless of the order the gateway returned, which is often randomized by
// map iteration on the server side.
func SortModels(models []string, mode string) []string {
	out := append([]string(nil), models...)
	switch NormalizeSortMode(mode) {
	case SortNameDesc:
		sort.SliceStable(out, func(i, j int) bool {
			return compareNatural(out[i], out[j]) > 0
		})
	case SortFamily:
		sort.SliceStable(out, func(i, j int) bool {
			if c := compareNatural(modelFamily(out[i]), modelFamily(out[j])); c != 0 {
				return c < 0
			}
			return compareNatural(out[i], out[j]) < 0
		})
	default:
		sort.SliceStable(out, func(i, j int) bool {
			return compareNatural(out[i], out[j]) < 0
		})
	}
	return out
}

// compareNatural orders strings case-insensitively while comparing digit runs
// numerically, so gpt-4 sorts before gpt-5 before gpt-10. The original strings
// break ties so the result is a total order.
func compareNatural(a, b string) int {
	la := strings.ToLower(a)
	lb := strings.ToLower(b)
	ai, bi := 0, 0
	for ai < len(la) && bi < len(lb) {
		if isASCIIDigit(la[ai]) && isASCIIDigit(lb[bi]) {
			as := ai
			for ai < len(la) && isASCIIDigit(la[ai]) {
				ai++
			}
			bs := bi
			for bi < len(lb) && isASCIIDigit(lb[bi]) {
				bi++
			}
			an := strings.TrimLeft(la[as:ai], "0")
			bn := strings.TrimLeft(lb[bs:bi], "0")
			if len(an) != len(bn) {
				if len(an) < len(bn) {
					return -1
				}
				return 1
			}
			if an != bn {
				return strings.Compare(an, bn)
			}
			continue
		}
		if la[ai] != lb[bi] {
			if la[ai] < lb[bi] {
				return -1
			}
			return 1
		}
		ai++
		bi++
	}
	if ai < len(la) {
		return 1
	}
	if bi < len(lb) {
		return -1
	}
	return strings.Compare(a, b)
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// modelFamily derives a grouping key from the leading name segments before the
// first version-like segment: claude-opus-4-6 -> claude-opus, gpt-5.1 -> gpt,
// deepseek-v3 -> deepseek.
func modelFamily(id string) string {
	lower := strings.ToLower(id)
	segments := strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(segments) == 0 {
		return lower
	}
	var parts []string
	for i, seg := range segments {
		if strings.ContainsFunc(seg, unicode.IsDigit) {
			if i == 0 {
				prefix := strings.TrimRightFunc(seg, func(r rune) bool { return unicode.IsDigit(r) })
				if prefix == "" {
					prefix = seg
				}
				if len(parts) == 0 || parts[len(parts)-1] != prefix {
					parts = append(parts, prefix)
				}
			}
			break
		}
		if len(parts) == 0 || parts[len(parts)-1] != seg {
			parts = append(parts, seg)
		}
	}
	if len(parts) == 0 {
		return lower
	}
	return strings.Join(parts, "-")
}
