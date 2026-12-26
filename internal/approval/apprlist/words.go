package apprlist

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/approval"
)

// Words is what a yes and a no do, in sentences for the reader.
type Words struct {
	// Approve is what happens on a yes, and Warning what about it cannot be
	// taken back.
	Approve []string `json:"approve"`
	Warning string   `json:"warning,omitempty" example:"Calls that were sent cannot be undone."`
	Decline string   `json:"decline" example:"The run stops, and nothing is sent."`
	// Blocked is why the request can only be declined.
	Blocked string `json:"blocked,omitempty"`
	// Outcome is what became of a request that no longer waits.
	Outcome string `json:"outcome,omitempty" example:"It is not done yet. Sam Ortiz can do it now."`
}

// speech is a page, the names on it, and who reads it.
type speech struct {
	p         *Page
	asker, by string
	reader    approval.Actor
}

// sentences are what one type of request says. done is what became of it when
// it was approved and carried out, and stays when it was not approved.
type sentences struct {
	yes         func(speech) []string
	warning     string
	no          func(speech) string
	done, stays func(speech) string
	// allows is what the person who asked may do after a yes, for a change
	// that somebody still has to make, and where they do it.
	allows, where string
	// again is whether the approval holds for the same change later too.
	again bool
}

const fullStop = "."

func always(text string) func(speech) string { return func(speech) string { return text } }

func (s speech) mine() bool { return strings.EqualFold(s.p.RequestedBy, s.reader.Email) }

// who is the person who asked, as the subject or the object of a sentence.
func (s speech) who(first bool) string {
	switch {
	case !s.mine():
		return s.asker
	case first:
		return "You"
	}
	return "you"
}

// env is an environment of a site or an application in a sentence.
func (s speech) env() string {
	if s.p.Request.Target == "prod" {
		return "production"
	}
	return s.p.Request.Target
}

func (s speech) now() int     { return s.p.Facts.Now.Version }
func (s speech) version() int { return s.p.Request.Version }

func calls(n int) string { return approval.Count(n, "call") }

// checked is the script that stopped what the request is about.
func (s speech) checked() string {
	if hs := s.p.Request.Handlers; len(hs) > 0 {
		return "the script “" + hs[0].Script + "”"
	}
	return "the platform"
}

// before is what goes on with the version in use, for a script or a form.
func before(with, none string) func(speech) string {
	return func(s speech) string {
		if v := s.p.Request.Changes.ApprovedVersion; v > 0 {
			return fmt.Sprintf(with, v)
		}
		return none
	}
}

func callYes(s speech) []string {
	n, until := s.p.Request.CallsAsked, "the time the person who approves it chooses"
	if s.p.CanDecide {
		until = "the time you choose"
	}
	if n == 1 {
		return []string{fmt.Sprintf("%s can make this call once, until %s.", s.who(true), until), "After that " + s.checked() + " stops such calls again."}
	}
	return []string{
		fmt.Sprintf("%s can make up to %s like this one, until %s.", s.who(true), calls(n), until),
		"After that, or when they are used up, " + s.checked() + " stops such calls again.",
	}
}

func callDone(s speech) string {
	r := s.p.Request
	allowed, tail := calls(r.CallsApproved)+" allowed.", ""
	if s.mine() && r.CallsUsed == 0 {
		tail = " Make the call again to use it."
	}
	switch {
	case r.CallsUsed == 0:
		return allowed + " None is used so far." + tail
	case r.CallsUsed >= r.CallsApproved:
		return allowed + " All are used, so the next one is stopped again."
	case r.CallsUsed == 1:
		return allowed + " 1 is used."
	}
	return fmt.Sprintf("%s %d are used.", allowed, r.CallsUsed)
}

func planYes(s speech) []string {
	plan := s.p.Request.Plan
	if plan == nil {
		return []string{"The automation sends what it planned."}
	}
	if plan.Mode == approval.PlanRerun {
		return []string{
			fmt.Sprintf("The automation runs again, and may make up to %s with %s.", calls(plan.MaxCalls), approval.Count(plan.MaxItems, "item")),
			"When it reaches that, it stops and asks again.",
		}
	}
	if plan.Calls == 1 {
		return []string{"The automation makes exactly this call, for " + s.who(false) + ". It starts at once.", "The call cannot be changed after this point."}
	}
	return []string{
		fmt.Sprintf("The automation makes exactly these %s, in this order, for %s. It starts at once.", calls(plan.Calls), s.who(false)),
		"The calls cannot be changed after this point.",
	}
}

func planDone(s speech) string {
	plan := s.p.Request.Plan
	if plan == nil || plan.Result == nil {
		return "It is being sent now."
	}
	res := plan.Result
	switch {
	case res.NextRequestID != "":
		return fmt.Sprintf("It stopped after %s, which is what was approved, and asked again for the rest.", calls(res.Sent))
	case res.Error != "":
		return fmt.Sprintf("%d of %s were made. Then the run stopped. The rest is not sent on its own.", res.Sent, calls(res.Of))
	case res.Sent == 1:
		return "The call was made."
	}
	return "All " + calls(res.Sent) + " were made."
}

// waits counts the runs that wait for a file version.
func (s speech) waits() (runs int) {
	if s.p.Request.File != nil {
		for _, n := range s.p.Request.File.NeededBy {
			runs += n.Waiting
		}
	}
	return runs
}

func waiting(runs int, one, many string) string {
	switch runs {
	case 0:
		return ""
	case 1:
		return "1 run that waits for it " + one + fullStop
	}
	return approval.Count(runs, "run") + " that wait for it " + many + fullStop
}

func fileYes(s speech) []string {
	who := "The automation"
	if f := s.p.Request.File; f != nil {
		switch n := len(f.NeededBy) + f.Others; {
		case n == 1 && f.Others == 0:
			who = "“" + f.NeededBy[0].Script + "”"
		case n > 1:
			who = approval.Count(n, "automation")
		}
	}
	first := fmt.Sprintf("%s can read version %d. %s", who, s.version(), waiting(s.waits(), "goes on at once", "go on at once"))
	return []string{strings.TrimSpace(first), "Approval covers this version only. The next version needs a new approval."}
}

func (s speech) olderFile(with, none string) string {
	if f := s.p.Request.File; f != nil && f.ApprovedBefore != nil {
		return fmt.Sprintf(with, f.ApprovedBefore.Version)
	}
	return none
}

func fileNo(s speech) string {
	said := []string{fmt.Sprintf("Version %d is not used.", s.version())}
	if w := waiting(s.waits(), "stops", "stop"); w != "" {
		said = append(said, w)
	}
	return strings.Join(append(said, s.olderFile("Later runs go on with version %d.", "No version is approved, so the automation cannot read the file.")), " ")
}

func fileStays(s speech) string {
	return strings.TrimSpace(fmt.Sprintf("Version %d is not used. ", s.version()) + s.olderFile("Later runs use version %d.", ""))
}

// inUse is done, or that a newer version was approved since.
func inUse(done func(speech) string) func(speech) string {
	return func(s speech) string {
		if s.now() > s.version() {
			return fmt.Sprintf("It was approved. Version %d is in use now.", s.now())
		}
		return done(s)
	}
}

func handlerYes(s speech) []string {
	out := []string{fmt.Sprintf("Version %d starts checking calls immediately.", s.version())}
	if s.p.CanDecide {
		return append(out, "The script runs with your permissions. Review the changes before you approve it.")
	}
	return append(out, "The script runs with the permissions of the person who approves it.")
}

func releaseYes(s speech) []string {
	visitors := "visitors"
	if h := s.p.Facts.Now.Hosts; len(h) > 0 {
		visitors += " of " + strings.Join(h, " and ")
	}
	if s.now() == 0 {
		return []string{fmt.Sprintf("Then %s see release %d. Nothing is on %s now.", visitors, s.version(), s.env())}
	}
	return []string{fmt.Sprintf("Then %s see release %d instead of release %d. The site can go back to release %d.", visitors, s.version(), s.now(), s.now())}
}

func redirectYes(s speech) []string {
	if s.p.Facts.KeepsPath {
		return []string{"Then everyone who opens the site lands on the other website and no longer sees this site. Page paths are kept: /bags opens /bags on the other website."}
	}
	return []string{"Then everyone who opens the site lands on the other website and no longer sees this site. Every page leads to the same address there."}
}

var asksVersion = regexp.MustCompile(`version \d+`)

// moved is the version an application would go to, as the sentence names it.
func (s speech) moved() string {
	if v := asksVersion.FindString(s.p.Asks); v != "" {
		return v
	}
	return "the previous version"
}

func moveYes(s speech) []string {
	if s.now() == 0 {
		return []string{"Then people see " + s.moved() + ". If something else is released first, it has to ask again."}
	}
	return []string{fmt.Sprintf("Then people see %s instead of version %d. If something else is released first, it has to ask again.", s.moved(), s.now())}
}

func (s speech) renamesScript() bool { return s.p.Request.Purpose == approval.PurposeScriptRename }

func renameYes(s speech) []string {
	what := "Its own address changes too. The old one stops working at once, anyone here can take that name, and people sign in again. The data in the application is kept."
	if s.renamesScript() {
		what = "It keeps its versions, its runs and its addresses. Anything that starts it by the old name will stop working."
	}
	if s.mine() {
		return []string{what, "You can also rename it yourself, without asking."}
	}
	return []string{what, "The owner can also rename it on its page, without asking."}
}

func one(text string) func(speech) []string { return func(speech) []string { return []string{text} } }

const (
	ofSite = "the page of the site"
	ofApp  = "the page of the application"
)

var says = map[string]sentences{
	TypeCall: {
		yes: callYes, warning: "What a call did cannot be taken back.", no: always("The call that was stopped stays stopped."),
		done: callDone, stays: always("The call was not made."),
	},
	TypePlan: {
		yes: planYes, warning: "Calls that were sent cannot be undone.", no: always("The run stops, and nothing is sent."),
		done: planDone, stays: always("Nothing was sent."),
	},
	TypeFile: {
		yes: fileYes, no: fileNo, stays: fileStays,
		done: func(s speech) string { return fmt.Sprintf("The automations can use version %d.", s.version()) },
	},
	TypeHandler: {
		yes: handlerYes, no: before("Version %d goes on checking calls.", "The script goes on checking nothing."),
		done: inUse(func(s speech) string {
			if strings.EqualFold(s.p.DecidedBy, s.reader.Email) {
				return fmt.Sprintf("Version %d checks calls now, with your rights.", s.version())
			}
			return fmt.Sprintf("Version %d checks calls now, with the rights of %s.", s.version(), s.by)
		}),
		stays: before("Version %d goes on checking calls.", "The script checks nothing."),
	},
	TypeForm: {
		yes: func(s speech) []string {
			return []string{
				"Anyone with its address can open this form and send it at once, without signing in.",
				fmt.Sprintf("Version %d sends the submitted form data to the automation.", s.version()),
			}
		},
		no:    before("Version %d stays open to everyone.", "The form stays closed to people who are not signed in."),
		done:  inUse(func(s speech) string { return fmt.Sprintf("Version %d is open to everyone.", s.version()) }),
		stays: before("Version %d stays open.", "The form is not open to everyone."),
	},
	TypeRelease: {
		allows: "put it there", where: ofSite, again: true, yes: releaseYes,
		no: func(s speech) string {
			if s.now() == 0 {
				return "Nothing is put on " + s.env() + fullStop
			}
			return fmt.Sprintf("Visitors go on seeing release %d.", s.now())
		},
		done:  func(s speech) string { return fmt.Sprintf("Release %d was put on %s.", s.version(), s.env()) },
		stays: func(s speech) string { return fmt.Sprintf("Release %d was not put on %s.", s.version(), s.env()) },
	},
	TypePublic: {
		allows: "make it public", where: ofSite,
		yes: func(s speech) []string {
			return []string{"Then anyone can open " + s.p.Request.Target + " without signing in, and search engines can find it."}
		},
		no:   always("Only people with access can open the site, as today."),
		done: always("The site was made public."), stays: always("The site stays closed to people without access."),
	},
	TypeRedirect: {
		allows: "switch it on", where: ofSite, again: true, yes: redirectYes, no: always("Visitors go on seeing the site."),
		done: always("The redirect was switched on."), stays: always("Visitors still see the site."),
	},
	TypeFolder: {
		allows: "change the folder", where: ofSite,
		yes: one("Visitors will then see the files in the new folder, including files added later."), no: always("Visitors go on seeing the folder of today."),
		done: always("The folder was changed."), stays: always("Visitors still see the folder from before."),
	},
	TypeApplication: {
		allows: "open it to them", where: ofSite, again: true,
		yes: func(s speech) []string {
			return []string{"Then everyone whom the provider of “" + s.p.Request.ApplicationName + "” signs in can open this site, also without an account here."}
		},
		no: always("Only people with access here can open the site, as today."), done: always("It was opened to them."),
		stays: always("Only people with access here can open the site."),
	},
	TypeIdentity: {
		allows: "switch it over", where: ofApp, again: true,
		yes: func(s speech) []string {
			return []string{"Then " + host(s.p.Facts.To) + " decides who gets in to " + s.env() + " of this application."}
		},
		no: always("Sign-in stays as it is."), stays: always("Sign-in stays as it was."),
		done: func(s speech) string { return host(s.p.Facts.To) + " signs people in now." },
	},
	TypeMove: {
		allows: "make this one release", where: ofApp, yes: moveYes,
		no: func(s speech) string {
			if s.now() == 0 {
				return "Nothing is released to " + s.env() + fullStop
			}
			return fmt.Sprintf("People go on using version %d.", s.now())
		},
		done: always("The application was released."), stays: always("It was not released."),
	},
	TypeRename: {
		allows: "change the name", where: ofApp, yes: renameYes, no: always("It keeps its name."),
		done: always("It has its new name."), stays: always("It keeps its name."),
	},
}

func host(address string) string {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		address = rest
	}
	name, _, _ := strings.Cut(address, "/")
	return name
}

// say writes the sentences of one request for its reader.
func say(s speech) Words {
	w, ok := says[s.p.Type]
	if !ok {
		return Words{Approve: []string{}}
	}
	out := Words{Approve: w.yes(s), Warning: w.warning, Decline: w.no(s)}
	if w.allows != "" {
		out.Approve = append([]string{s.allowed(w)}, out.Approve...)
	}
	if f := s.p.Request.File; f != nil && !f.Kept {
		out.Blocked = fmt.Sprintf("Version %d was deleted. It can no longer be approved. Decline the request, so that the automations stop waiting.", s.version())
	}
	if s.p.Facts.disconnected {
		out.Blocked = "The connection was deleted since."
	}
	out.Outcome = s.outcome(w)
	return out
}

// outcome is what became of the request, "" while it waits.
func (s speech) outcome(w sentences) string {
	switch {
	case s.p.Status == approval.StatusPending:
		return ""
	case s.p.Status != approval.StatusApproved:
		return w.stays(s)
	case w.allows != "" && !s.p.Facts.Done:
		return s.toDo(w)
	}
	return w.done(s)
}

// allowed says that a yes to a site or an application only allows the change
// (#3332).
func (s speech) allowed(w sentences) string {
	whom := s.who(false)
	if s.p.ByAgent && s.mine() {
		whom = "your assistant"
	} else if s.p.ByAgent {
		whom += "’s assistant"
	}
	how := ", once"
	if w.again {
		how = ", now or later, without another approval"
	}
	return "This allows " + whom + " to " + w.allows + how + ". This does not start automatically."
}

func (s speech) toDo(w sentences) string {
	where := w.where
	if s.p.Type == TypeRename && s.renamesScript() {
		where = "the page of the automation"
	}
	switch {
	case !s.mine():
		return "It is not done yet. " + s.asker + " can do it now."
	case s.p.ByAgent:
		return "It is not done yet. Ask your assistant to do it now, or do it yourself on " + where + fullStop
	}
	return "It is not done yet. You can do it now, on " + where + fullStop
}

// folderChange reads one line of a folder request (siteenv's folderAfter).
var folderChange = regexp.MustCompile(`^(\S+) from (.+) to ([a-z]+(?:/[^:]+)?:.*)$`)

// wanted is what a request would change something to, from the request itself.
func wanted(r *approval.Request) Facts {
	var out Facts
	switch r.Purpose {
	case approval.PurposeSiteRedirect:
		keeps, to, _ := strings.Cut(strings.TrimPrefix(r.SourceSHA256, "redirect:"), ":")
		out.To, out.KeepsPath = to, keeps == "true"
	case approval.PurposeSiteFolder:
		for line := range strings.SplitSeq(r.Rendering, "\n") {
			if m := folderChange.FindStringSubmatch(line); m != nil {
				out.Folders = append(out.Folders, Folder{Path: m[1], Now: m[2], To: m[3]})
			}
		}
	case approval.PurposeApplicationIdentity, approval.PurposeSiteApplication:
		out.To, _, _ = strings.Cut(r.Rendering, " as client ")
	case approval.PurposeApplicationRename, approval.PurposeScriptRename:
		out.To = r.Target
	}
	return out
}
