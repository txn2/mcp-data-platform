package textpatch

import "strings"

// reportBlocks is what a locate by whole lines answers (#3239): every line of
// a hit once, with the lines around it. Hits whose windows overlap or touch
// share one block, which is a Match whose Line, Offset and Section are its
// first hit's and whose Lines carry the offsets of the hits on them. It
// reports the first limit blocks and how many there are.
func reportBlocks(body string, spans []span, secs []Section, around, limit int) (blocks []Match, total int) {
	// A final line break ends the last line; it does not start another.
	lines := strings.Split(strings.TrimSuffix(body, newline), newline)
	blocks = []Match{}
	// to is the last line of the block being built, and at the line the scan
	// has counted to, so a document is read once however many hits it has.
	to, at := 0, lineCounter{body: body, line: 1}
	for _, s := range spans {
		first := min(at.lineOf(s.start), len(lines))
		last := min(lineAfter(body, s, first), len(lines))
		if from := max(1, first-around); total == 0 || from > to+1 {
			total++
			to = from - 1
			if total <= limit {
				blocks = append(blocks, Match{Line: first, Offset: s.start, Section: sectionAt(secs, s.start)})
			}
		}
		end := max(to, min(len(lines), last+around))
		if total <= limit {
			b := &blocks[total-1]
			b.Lines = append(b.Lines, numberedLines(lines, to+1, end)...)
			markLines(b.Lines, first, last, s.start)
		}
		to = end
	}
	return blocks, total
}

// lineCounter answers the line of offsets asked in ascending order, counting
// each stretch of the document once.
type lineCounter struct {
	body         string
	offset, line int
}

func (c *lineCounter) lineOf(offset int) int {
	c.line += strings.Count(c.body[c.offset:offset], newline)
	c.offset = offset
	return c.line
}

// lineAfter is the line a hit starting on line first ends on. A hit that ends
// in a line break ends on the line it breaks.
func lineAfter(body string, s span, first int) int {
	return first + strings.Count(body[s.start:max(s.start, s.end-1)], newline)
}

// numberedLines is the whole lines from first to last, 1-based.
func numberedLines(lines []string, first, last int) []Line {
	out := make([]Line, 0, max(0, last-first+1))
	for n := first; n <= last; n++ {
		out = append(out, Line{Number: n, Text: lines[n-1]})
	}
	return out
}

// markLines records a hit's offset on each line from first to last. lines are
// consecutive, so a line's place follows from its number.
func markLines(lines []Line, first, last, offset int) {
	for n := first; n <= last; n++ {
		l := &lines[n-lines[0].Number]
		l.Offsets = append(l.Offsets, offset)
	}
}
