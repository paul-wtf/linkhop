package matching

func sequenceRatio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	sm := newSequenceMatcher(ra, rb)
	if total := len(ra) + len(rb); total > 0 {
		return 2.0 * float64(sm.matchedRunes(0, len(ra), 0, len(rb))) / float64(total)
	}
	return 1.0
}

type sequenceMatcher struct {
	a, b []rune
	b2j  map[rune][]int
}

func newSequenceMatcher(a, b []rune) *sequenceMatcher {
	b2j := make(map[rune][]int)
	for i, r := range b {
		b2j[r] = append(b2j[r], i)
	}
	if n := len(b); n >= 200 {
		popular := n/100 + 1
		for r, idxs := range b2j {
			if len(idxs) > popular {
				delete(b2j, r)
			}
		}
	}
	return &sequenceMatcher{a: a, b: b, b2j: b2j}
}

func (sm *sequenceMatcher) findLongestMatch(alo, ahi, blo, bhi int) (besti, bestj, bestsize int) {
	besti, bestj = alo, blo
	j2len := map[int]int{}
	for i := alo; i < ahi; i++ {
		newj2len := map[int]int{}
		for _, j := range sm.b2j[sm.a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := j2len[j-1] + 1
			newj2len[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		j2len = newj2len
	}

	for besti > alo && bestj > blo && sm.a[besti-1] == sm.b[bestj-1] {
		besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi && sm.a[besti+bestsize] == sm.b[bestj+bestsize] {
		bestsize++
	}
	return besti, bestj, bestsize
}

func (sm *sequenceMatcher) matchedRunes(alo, ahi, blo, bhi int) int {
	i, j, k := sm.findLongestMatch(alo, ahi, blo, bhi)
	if k == 0 {
		return 0
	}
	total := k
	if alo < i && blo < j {
		total += sm.matchedRunes(alo, i, blo, j)
	}
	if i+k < ahi && j+k < bhi {
		total += sm.matchedRunes(i+k, ahi, j+k, bhi)
	}
	return total
}
