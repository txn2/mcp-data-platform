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
	Warning string   `json:"warning,omitempty" example:"Calls cannot be undone after they are made."`
	Decline string   `json:"decline" example:"The run stops and no calls are made."`
	// Blocked is why the request can only be declined.
	Blocked string `json:"blocked,omitempty"`
	// Outcome is what became of a request that no longer waits.
	Outcome string `json:"outcome,omitempty" example:"Not completed yet. Sam Ortiz can do this now."`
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
	n, until := s.p.Request.CallsAsked, "the time set by the approver"
	if s.p.CanDecide {
		until = "the time you set"
	}
	if n == 1 {
		return []string{fmt.Sprintf("%s can make this call once until %s.", s.who(true), until), "After that, " + s.checked() + " will block these calls again."}
	}
	return []string{
		fmt.Sprintf("%s can make up to %s of this kind until %s.", s.who(true), calls(n), until),
		"After that, or once all are used, " + s.checked() + " will block these calls again.",
	}
}

func callDone(s speech) string {
	r := s.p.Request
	allowed, tail := calls(r.CallsApproved)+" allowed.", ""
	if s.mine() && r.CallsUsed == 0 {
		tail = " Repeat the call to use the approval."
	}
	switch {
	case r.CallsUsed == 0:
		return allowed + " None used yet." + tail
	case r.CallsUsed >= r.CallsApproved:
		return allowed + " All used. Further calls need a new approval."
	case r.CallsUsed == 1:
		return allowed + " 1 used."
	}
	return fmt.Sprintf("%s %d used.", allowed, r.CallsUsed)
}

func planYes(s speech) []string {
	plan := s.p.Request.Plan
	if plan == nil {
		return []string{"The automation will make the planned calls."}
	}
	if plan.Mode == approval.PlanRerun {
		return []string{
			fmt.Sprintf("The automation will run again and can make up to %s with %s.", calls(plan.MaxCalls), approval.Count(plan.MaxItems, "item")),
			"If it needs more, it stops and requests approval again.",
		}
	}
	if plan.Calls == 1 {
		return []string{"The automation will make this call for " + s.who(false) + ". It starts immediately.", "The call cannot be changed after approval."}
	}
	return []string{
		fmt.Sprintf("The automation will make these %s in this order for %s. It starts immediately.", calls(plan.Calls), s.who(false)),
		"The calls cannot be changed after approval.",
	}
}

func planDone(s speech) string {
	plan := s.p.Request.Plan
	if plan == nil || plan.Result == nil {
		return "The calls are in progress."
	}
	res := plan.Result
	switch {
	case res.NextRequestID != "":
		return fmt.Sprintf("It stopped after the approved %s and requested approval for the rest.", calls(res.Sent))
	case res.Error != "":
		return fmt.Sprintf("%d of %s were made before the run stopped. The remaining calls will not be made automatically.", res.Sent, calls(res.Of))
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

func waiting(runs int, what string) string {
	if runs == 0 {
		return ""
	}
	return approval.Count(runs, "waiting run") + " " + what + fullStop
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
	first := fmt.Sprintf("%s can read version %d. %s", who, s.version(), waiting(s.waits(), "will continue immediately"))
	return []string{strings.TrimSpace(first), "Approval covers this version only. The next version needs a new approval."}
}

func (s speech) olderFile(with, none string) string {
	if f := s.p.Request.File; f != nil && f.ApprovedBefore != nil {
		return fmt.Sprintf(with, f.ApprovedBefore.Version)
	}
	return none
}

func fileNo(s speech) string {
	said := []string{fmt.Sprintf("Version %d will not be used.", s.version())}
	if w := waiting(s.waits(), "will stop"); w != "" {
		said = append(said, w)
	}
	return strings.Join(append(said, s.olderFile("Later runs continue to use version %d.", "The automation cannot read the file until a version is approved.")), " ")
}

func fileStays(s speech) string {
	return strings.TrimSpace(fmt.Sprintf("Version %d is not used. ", s.version()) + s.olderFile("Later runs use version %d.", ""))
}

// inUse is done, or that a newer version was approved since.
func inUse(done func(speech) string) func(speech) string {
	return func(s speech) string {
		if s.now() > s.version() {
			return fmt.Sprintf("Approved. Version %d is now in use.", s.now())
		}
		return done(s)
	}
}

func handlerYes(s speech) []string {
	out := []string{fmt.Sprintf("Version %d will start checking calls immediately.", s.version())}
	if s.p.CanDecide {
		return append(out, "The script will run with your permissions. Review the changes before you approve it.")
	}
	return append(out, "The script will run with the permissions of the approver.")
}

func releaseYes(s speech) []string {
	visitors := "visitors"
	if h := s.p.Facts.Now.Hosts; len(h) > 0 {
		visitors += " of " + strings.Join(h, " and ")
	}
	if s.now() == 0 {
		return []string{fmt.Sprintf("Release %[2]d will be shown to %[1]s. %[3]s currently has no release.", visitors, s.version(), s.env())}
	}
	return []string{fmt.Sprintf("Release %[2]d will be shown to %[1]s instead of release %[3]d. You can roll back to release %[4]d.", visitors, s.version(), s.now(), s.now())}
}

func redirectYes(s speech) []string {
	if s.p.Facts.KeepsPath {
		return []string{"Visitors will be redirected to the other website. The page path is kept: /bags opens /bags on the other website."}
	}
	return []string{"Visitors will be redirected to the other website. All pages redirect to the same address."}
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
		return []string{"This releases " + s.moved() + ". If another version is released first, a new request is needed."}
	}
	return []string{fmt.Sprintf("This releases %s and replaces version %d. If another version is released first, a new request is needed.", s.moved(), s.now())}
}

func (s speech) renamesScript() bool { return s.p.Request.Purpose == approval.PurposeScriptRename }

func renameYes(s speech) []string {
	what := "The address of the application changes as well. The old address stops working immediately, the old name becomes available to others, and users have to sign in again. The data is kept."
	if s.renamesScript() {
		what = "Versions, runs and addresses are kept. Anything that starts the automation by its old name will stop working."
	}
	if s.mine() {
		return []string{what, "You can also rename it yourself without a request."}
	}
	return []string{what, "The owner can also rename it without a request."}
}

func one(text string) func(speech) []string { return func(speech) []string { return []string{text} } }

const (
	ofSite = "the page of the site"
	ofApp  = "the page of the application"
)

var says = map[string]sentences{
	TypeCall: {
		yes: callYes, warning: "The effect of a call cannot be undone.", no: always("The call remains blocked."),
		done: callDone, stays: always("The call was not made."),
	},
	TypePlan: {
		yes: planYes, warning: "Calls cannot be undone after they are made.", no: always("The run stops and no calls are made."),
		done: planDone, stays: always("No calls were made."),
	},
	TypeFile: {
		yes: fileYes, no: fileNo, stays: fileStays,
		done: func(s speech) string { return fmt.Sprintf("The automations can use version %d.", s.version()) },
	},
	TypeHandler: {
		yes: handlerYes, no: before("Version %d continues to check calls.", "The script will not check calls."),
		done: inUse(func(s speech) string {
			if strings.EqualFold(s.p.DecidedBy, s.reader.Email) {
				return fmt.Sprintf("Version %d now checks calls with your permissions.", s.version())
			}
			return fmt.Sprintf("Version %d now checks calls with the permissions of %s.", s.version(), s.by)
		}),
		stays: before("Version %d continues to check calls.", "The script does not check calls."),
	},
	TypeForm: {
		yes: func(s speech) []string {
			return []string{
				"Anyone with the address will be able to open and submit this form without signing in.",
				fmt.Sprintf("Version %d sends the submitted form data to the automation.", s.version()),
			}
		},
		no:    before("Version %d remains public.", "The form continues to require sign-in."),
		done:  inUse(func(s speech) string { return fmt.Sprintf("Version %d is public.", s.version()) }),
		stays: before("Version %d remains public.", "The form requires sign-in."),
	},
	TypeRelease: {
		allows: "publish this release", where: ofSite, again: true, yes: releaseYes,
		no: func(s speech) string {
			if s.now() == 0 {
				return "No release will be published to " + s.env() + fullStop
			}
			return fmt.Sprintf("Visitors continue to see release %d.", s.now())
		},
		done:  func(s speech) string { return fmt.Sprintf("Release %d was published to %s.", s.version(), s.env()) },
		stays: func(s speech) string { return fmt.Sprintf("Release %d was not published to %s.", s.version(), s.env()) },
	},
	TypePublic: {
		allows: "make it public", where: ofSite,
		yes: func(s speech) []string {
			return []string{"Anyone will be able to open " + s.p.Request.Target + " without signing in, and search engines can index it."}
		},
		no:   always("The site remains available only to people with access."),
		done: always("The site is public."), stays: always("The site remains available only to people with access."),
	},
	TypeRedirect: {
		allows: "turn on the redirect", where: ofSite, again: true, yes: redirectYes, no: always("Visitors continue to see the site."),
		done: always("The redirect was turned on."), stays: always("Visitors continue to see the site."),
	},
	TypeFolder: {
		allows: "change the folder", where: ofSite,
		yes: one("Visitors will then see the files in the new folder, including files added later."), no: always("Visitors continue to see the current folder."),
		done: always("The folder was changed."), stays: always("Visitors continue to see the previous folder."),
	},
	TypeApplication: {
		allows: "give these users access", where: ofSite, again: true,
		yes: func(s speech) []string {
			return []string{"Everyone who can sign in to “" + s.p.Request.ApplicationName + "” will be able to open this site, including people without an account in this portal."}
		},
		no: always("The site remains available only to people with access."), done: always("The users of the application now have access."),
		stays: always("The site remains available only to people with access."),
	},
	TypeIdentity: {
		allows: "change the sign-in service", where: ofApp, again: true,
		yes: func(s speech) []string {
			return []string{"Users of " + s.env() + " will sign in through " + host(s.p.Facts.To) + "."}
		},
		no: always("The sign-in service is not changed."), stays: always("The sign-in service was not changed."),
		done: func(s speech) string { return "Users now sign in through " + host(s.p.Facts.To) + "." },
	},
	TypeMove: {
		allows: "make this release", where: ofApp, yes: moveYes,
		no: func(s speech) string {
			if s.now() == 0 {
				return "No release will be made to " + s.env() + fullStop
			}
			return fmt.Sprintf("Version %d remains in use.", s.now())
		},
		done: always("The application was released."), stays: always("The application was not released."),
	},
	TypeRename: {
		allows: "change the name", where: ofApp, yes: renameYes, no: always("The name is not changed."), done: always("The name was changed."), stays: always("The name was not changed."),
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
	if s.p.Type == TypeRelease {
		// What the site's application lacked there when it was asked (#3707).
		out.Warning = s.p.Request.Rendering
	}
	if w.allows != "" {
		out.Approve = append([]string{s.allowed(w)}, out.Approve...)
	}
	if f := s.p.Request.File; f != nil && !f.Kept {
		out.Blocked = fmt.Sprintf("Version %d was deleted and can no longer be approved. Decline the request to release the waiting automations.", s.version())
	}
	if s.p.Facts.disconnected {
		out.Blocked = "The connection has been deleted."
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
		how = " without another approval"
	}
	return "This allows " + whom + " to " + w.allows + how + ". It is not done automatically."
}

func (s speech) toDo(w sentences) string {
	where := w.where
	if s.p.Type == TypeRename && s.renamesScript() {
		where = "the page of the automation"
	}
	switch {
	case !s.mine():
		return "Not completed yet. " + s.asker + " can do this now."
	case s.p.ByAgent:
		return "Not completed yet. Ask your assistant to do this, or do it yourself on " + where + fullStop
	}
	return "Not completed yet. You can do this now on " + where + fullStop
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
