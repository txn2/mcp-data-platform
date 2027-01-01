package chat

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/mdwords"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// About is who is in a chat and what was sent in it.
type About struct {
	// People is everyone in it, the caller included.
	People []Person `json:"people"`
	// Files is the files of its messages, the latest 200.
	Files []SharedFile `json:"files"`
	// Work is the work items that its last messages name and the caller can open,
	// by their references.
	Work []string `json:"work" example:"WEB-12"`
	// KeptDays is after how many days a message is removed, left out where messages
	// are kept without limit.
	KeptDays int `json:"kept_days,omitempty" example:"365"`
}

// SharedFile is a file with the message it was sent in.
type SharedFile struct {
	File
	At      time.Time `json:"at"`
	By      Person    `json:"by"`
	Message string    `json:"message"`
}

// About is what a chat's own page says of it.
func (s *Service) About(ctx context.Context, c Caller, id string) (*About, error) {
	o, err := s.open(ctx, c, id)
	if err != nil {
		return nil, err
	}
	out := About{People: append([]Person{}, o.people...), KeptDays: max(s.cfg.KeptDays, 0)}
	if !o.direct() {
		if out.People, err = s.inProject(ctx, id); err != nil {
			return nil, err
		}
	}
	if out.Files, err = s.sharedFiles(ctx, o, filesHereSQL, id); err != nil {
		return nil, err
	}
	known, err := s.roster(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out.Files {
		out.Files[i].By, out.Files[i].At = personIn(known, out.Files[i].By.Email), out.Files[i].At.UTC()
	}
	out.Work, err = s.workIn(ctx, c, o)
	return &out, err
}

// inProject is everyone a project's team lets in, by name.
func (s *Service) inProject(ctx context.Context, projectID string) ([]Person, error) {
	lines, err := s.cfg.Projects.Team(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("reading who is in a project's chat: %w", err)
	}
	known, err := s.roster(ctx)
	if err != nil {
		return nil, err
	}
	out, emails := []Person{}, []string{}
	for _, p := range known.On(lines) {
		out = append(out, Person{Email: p.Email, Name: nameOr(p.Name, p.Email)})
		emails = append(emails, p.Email)
	}
	here, err := s.here(ctx, emails)
	for i := range out {
		out[i].Here = here[out[i].Email]
	}
	return out, err
}

const hereSQL = `SELECT email FROM portal_here WHERE email = ANY($1) AND seen_at > NOW() - INTERVAL '75 seconds'`

// here is which of these people have the portal open.
func (s *Service) here(ctx context.Context, emails []string) (map[string]bool, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, hereSQL, pq.Array(emails))
	if err != nil {
		return nil, fmt.Errorf("reading who has the portal open: %w", err)
	}
	out := map[string]bool{}
	err = each(rows, func() error {
		var email string
		err := scan(rows, &email)
		out[email] = true
		return err
	})
	return out, err
}

const (
	// readForWork is how many of the last messages are read for work items.
	readForWork = 1000
	maxWork     = 50
)

const (
	bodiesSQL = `SELECT id, body FROM chat_messages WHERE chat_id = $1 AND deleted_at IS NULL ORDER BY seq DESC LIMIT $2`
	// workSQL keeps the references that name an item of a project the caller opens.
	workSQL = `SELECT p.work_key, w.number FROM unnest($1::TEXT[], $2::INT[]) x(key, number)
		JOIN projects p ON p.work_key = x.key JOIN project_work w ON w.project_id = p.id AND w.number = x.number
		WHERE $3 OR p.id = ANY($4)`
)

// reference finds what reads as the reference of a work item.
var reference = regexp.MustCompile(`\b[A-Z][A-Z0-9]{0,9}-[1-9]\d{0,8}\b`)

func (s *Service) workIn(ctx context.Context, c Caller, o *opened) ([]string, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, bodiesSQL, o.id, readForWork)
	if err != nil {
		return nil, fmt.Errorf("reading the work items of a chat: %w", err)
	}
	var named []string
	err = each(rows, func() error {
		var id, body string
		if err := scan(rows, &id, &body); err != nil {
			return err
		}
		text := s.text(o.direct(), o.id, id, body)
		for _, ref := range reference.FindAllString(text, maxWork) {
			if !slices.Contains(named, ref) && len(named) < readForWork {
				named = append(named, ref)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	opens, err := s.worksOpen(ctx, c, named)
	named = slices.DeleteFunc(named, func(ref string) bool { return !opens[ref] })
	return append([]string{}, named[:min(len(named), maxWork)]...), err
}

func (s *Service) worksOpen(ctx context.Context, c Caller, refs []string) (map[string]bool, error) {
	keys, numbers := make([]string, 0, len(refs)), make([]int64, 0, len(refs))
	for _, ref := range refs {
		if key, n, ok := workref.Split(ref); ok {
			keys, numbers = append(keys, key), append(numbers, int64(n))
		}
	}
	rows, err := s.cfg.DB.QueryContext(ctx, workSQL, pq.Array(keys), pq.Array(numbers), c.projects.All, pq.Array(c.projects.Projects))
	if err != nil {
		return nil, fmt.Errorf("reading the work items of a chat: %w", err)
	}
	out := map[string]bool{}
	err = each(rows, func() error {
		var key string
		var n int
		err := scan(rows, &key, &n)
		out[key+"-"+strconv.Itoa(n)] = true
		return err
	})
	return out, err
}

// SayWriting tells who has the chat open that the caller is writing in it.
func (s *Service) SayWriting(ctx context.Context, c Caller, id string) error {
	if _, err := s.writable(ctx, c, id); err != nil {
		return err
	}
	if s.cfg.Writing == nil {
		return nil
	}
	if err := s.cfg.Writing.Say(ctx, id, c.Email); err != nil {
		return fmt.Errorf("saying who writes: %w", err)
	}
	return nil
}

// WhoWrites is who is writing in the chat now, without the caller.
func (s *Service) WhoWrites(ctx context.Context, c Caller, id string) ([]Person, error) {
	if _, err := s.open(ctx, c, id); err != nil {
		return nil, err
	}
	out := []Person{}
	if s.cfg.Writing == nil {
		return out, nil
	}
	known, err := s.roster(ctx)
	if err != nil {
		return nil, err
	}
	for _, email := range s.cfg.Writing.In(id) {
		if email != c.Email {
			out = append(out, personIn(known, email))
		}
	}
	return out, nil
}

// Found is a message that a search found.
type Found struct {
	// Chat is the chat without its newest message.
	Chat    Chat    `json:"chat"`
	Message Message `json:"message"`
	// Excerpt is the words around what was searched for, in one line.
	Excerpt string `json:"excerpt"`
}

const (
	// maxFound is how many messages a search answers, and maxOpened how many
	// messages of chats between people it decrypts to find them.
	maxFound  = 50
	maxOpened = 100_000
	// minSearched is how many characters a search has at least.
	minSearched = 2
)

// hit is a message a search found, before it is read whole.
type hit struct {
	chat, id, text string
	at             time.Time
}

const (
	searchProjectsSQL = `SELECT m.chat_id, m.id, m.body, m.created_at FROM chat_messages m JOIN chats c ON c.id = m.chat_id
  LEFT JOIN chat_reads r ON r.chat_id = c.id AND r.email = $1
 WHERE c.project_id IS NOT NULL AND (c.project_id = ANY($2) OR $3 AND r.chat_id IS NOT NULL) AND ($4 = '' OR c.id = $4)
   AND m.deleted_at IS NULL AND m.body ILIKE ALL($5)
 ORDER BY m.created_at DESC, m.id LIMIT $6`
	searchDirectSQL = `SELECT m.chat_id, m.id, m.body, m.created_at FROM chat_messages m JOIN chats c ON c.id = m.chat_id
 WHERE c.people_key IS NOT NULL AND m.deleted_at IS NULL AND ($2 = '' OR c.id = $2) AND c.id IN (` + inDirect + `$1)
 ORDER BY m.created_at DESC, m.id LIMIT $3`
)

var errTooShort = refused(http.StatusBadRequest, "search for two characters or more")

// Search finds messages that hold every word of text, the newest first, in the chats
// of the caller, or in the one that is named.
func (s *Service) Search(ctx context.Context, c Caller, text, chat string) (found []Found, more bool, err error) {
	if utf8.RuneCountInString(strings.TrimSpace(text)) < minSearched {
		return nil, false, errTooShort
	}
	words := strings.Fields(strings.ToLower(text))
	hits, more, err := s.hitsFor(ctx, c, words, chat)
	if err != nil {
		return nil, false, err
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.at.Compare(a.at) })
	if len(hits) > maxFound {
		hits, more = hits[:maxFound], true
	}
	found, err = s.found(ctx, c, words, hits)
	return found, more, err
}

// hitsFor is the messages of every kind of chat, or of the one that is named. more is
// set where not every message was looked at.
func (s *Service) hitsFor(ctx context.Context, c Caller, words []string, chat string) (hits []hit, more bool, err error) {
	projects, direct := true, c.direct && s.sealed()
	var in *opened
	if chat != "" {
		if in, err = s.open(ctx, c, chat); err != nil {
			return nil, false, err
		}
		projects, direct = !in.direct(), direct && in.direct()
	}
	if projects {
		if hits, err = s.searchProjects(ctx, c, words, in); err != nil {
			return nil, false, err
		}
	}
	if !direct {
		return hits, false, nil
	}
	private, all, err := s.searchDirect(ctx, c, words, chat)
	return append(hits, private...), !all, err
}

// InProjects finds the messages of project chats that hold every word of text, for
// the search over everything there is to find (#3602). Chats between people are
// searched only where they are asked for, by manage_chat and the Chat page.
func (s *Service) InProjects(ctx context.Context, email, text string, limit int) ([]Found, error) {
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 || email == "" {
		return nil, nil
	}
	c := Caller{Email: strings.ToLower(email), projects: knowledgepage.Projects(ctx)}
	hits, err := s.searchProjects(ctx, c, words, nil)
	if err != nil {
		return nil, err
	}
	return s.found(ctx, c, words, hits[:min(len(hits), limit)])
}

const searching = "searching chats: %w"

var likePattern = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (s *Service) searchProjects(ctx context.Context, c Caller, words []string, in *opened) ([]hit, error) {
	args, err := s.reach(ctx, c)
	if err != nil {
		return nil, err
	}
	projects, id := args[1], ""
	if in != nil {
		projects, id = array([]string{in.id}), in.id // one that was opened
	}
	holding := make([]string, 0, len(words))
	for _, w := range words {
		holding = append(holding, "%"+likePattern.Replace(w)+"%")
	}
	rows, err := s.cfg.DB.QueryContext(ctx, searchProjectsSQL, c.Email, projects, c.projects.All, id, pq.Array(holding), maxFound+1)
	if err != nil {
		return nil, fmt.Errorf(searching, err)
	}
	hits, _, err := hitsIn(rows, func(h hit) (string, bool) { return h.text, true })
	return hits, err
}

// searchDirect decrypts the messages of the caller's chats with people, the newest
// first, until enough of them hold the words. all is set where every one was read.
func (s *Service) searchDirect(ctx context.Context, c Caller, words []string, chat string) (hits []hit, all bool, err error) {
	rows, err := s.cfg.DB.QueryContext(ctx, searchDirectSQL, c.Email, chat, maxOpened)
	if err != nil {
		return nil, false, fmt.Errorf(searching, err)
	}
	hits, read, err := hitsIn(rows, func(h hit) (string, bool) {
		text := s.text(true, h.chat, h.id, h.text)
		low := strings.ToLower(text)
		lacks := func(word string) bool { return !strings.Contains(low, word) }
		return text, text != unreadable && !slices.ContainsFunc(words, lacks)
	})
	return hits, read < maxOpened, err
}

// hitsIn is the rows that holds keeps, one more at most than a search answers, and
// how many were read.
func hitsIn(rows *sql.Rows, holds func(hit) (text string, yes bool)) (out []hit, read int, err error) {
	defer func() { _ = rows.Close() }()
	for len(out) <= maxFound && rows.Next() {
		read++
		var h hit
		if err := rows.Scan(&h.chat, &h.id, &h.text, &h.at); err != nil {
			return nil, read, fmt.Errorf(searching, err)
		}
		if text, yes := holds(h); yes {
			h.text = text
			out = append(out, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, read, fmt.Errorf(searching, err)
	}
	return out, read, nil
}

// found reads each hit as its chat shows it.
func (s *Service) found(ctx context.Context, c Caller, words []string, hits []hit) ([]Found, error) {
	ids := map[string][]string{}
	for _, h := range hits {
		ids[h.chat] = append(ids[h.chat], h.id)
	}
	messages := map[string]Found{}
	for chat, of := range ids {
		if err := s.foundIn(ctx, c, chat, of, messages); err != nil {
			return nil, err
		}
	}
	out := make([]Found, 0, len(hits))
	for _, h := range hits {
		if f, there := messages[h.id]; there && f.Message.Deleted == nil {
			f.Excerpt = excerpt(h.text, words)
			out = append(out, f)
		}
	}
	return out, nil
}

// foundIn puts the messages of one chat into the found, by their ids.
func (s *Service) foundIn(ctx context.Context, c Caller, chat string, ids []string, into map[string]Found) error {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return err
	}
	listed, err := s.chats(ctx, c, oneSQL, c.Email, chat)
	if err != nil || len(listed) == 0 {
		return err
	}
	listed[0].Last = nil
	rows, err := s.rows(ctx, byIDsSQL, chat, pq.Array(ids))
	if err != nil {
		return err
	}
	filled, err := s.fill(ctx, c, o, rows)
	for _, m := range filled {
		into[m.ID] = Found{Chat: listed[0], Message: m}
	}
	return err
}

const (
	excerptBefore = 60
	excerptAfter  = 140
)

// excerpt is the words of a message around the first that was searched for.
func excerpt(text string, words []string) string {
	line := mdwords.Start(text, MaxText)
	at := firstOf(strings.ToLower(line), words)
	// Lower case can be longer than what it is of, and the place then another one.
	if at > len(line) || !utf8.RuneStart((line + " ")[at]) {
		at = 0
	}
	before, after := []rune(line[:at]), []rune(line[at:])
	out := ""
	if len(before) > excerptBefore {
		before, out = before[len(before)-excerptBefore:], "…"
	}
	out += string(before)
	if len(after) > excerptAfter {
		return out + string(after[:excerptAfter]) + "…"
	}
	return out + string(after)
}

// firstOf is where the first of words begins in line, 0 where none is in it.
func firstOf(line string, words []string) int {
	first := -1
	for _, w := range words {
		if at := strings.Index(line, w); at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}
	return max(first, 0)
}
