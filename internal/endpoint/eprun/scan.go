package eprun

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/filescan"
)

// scanBudget bounds scanning every file of one submission, which holds a
// handler slot meanwhile. A file it runs out on was not scanned, and is
// refused.
const scanBudget = time.Minute

// scanFiles has the file scanner check each file sent in a field that asks for
// it (#3032), before the script runs and before any file is saved. A file it
// does not find clean refuses the submission: the submitter is told which file
// and why, and the error, which the form's history keeps, names the field and
// the verdict and nothing of the file.
func (r *Runner) scanFiles(ctx context.Context, ok checked) (*Response, error) {
	scanned := map[string]bool{}
	for _, f := range ok.spec.Fields {
		scanned[f.Name] = f.Scan
	}
	ctx, cancel := context.WithTimeout(ctx, scanBudget)
	defer cancel()
	told := map[string]string{}
	verdicts := map[string]string{}
	var kept []string
	for _, u := range ok.uploads {
		if !scanned[u.Field] {
			continue
		}
		refusal, refused := errors.AsType[*filescan.RefusedError](r.Scanner.Admit(ctx, filescan.SourceForm, u.Data))
		if !refused {
			continue
		}
		verdicts[u.Field+"\x00"+u.Name] = scanFault(refusal)
		if told[u.Field] == "" {
			told[u.Field] = scanMessage(u, refusal)
		}
		kept = append(kept, fmt.Sprintf("file field %q: %s", u.Field, refusal.Error()))
		if refusal.Retry() {
			break // the scanner is not answering: the other files would each wait for it as long
		}
	}
	if len(kept) == 0 {
		return nil, nil //nolint:nilnil // no refusal, and nothing to record
	}
	resp := refusedFields(told, ok.spec.FileFaults(ok.uploads, func(f epform.Field, u epform.Upload) string { return verdicts[f.Name+"\x00"+u.Name] }))
	return &resp, errors.New("the submission was refused: " + strings.Join(kept, "; "))
}

// scanMessage is what the submitter of a refused file is told.
func scanMessage(u epform.Upload, refusal *filescan.RefusedError) string {
	switch {
	case refusal.Verdict == filescan.VerdictInfected:
		return u.Label() + " was refused, because a virus was found in it."
	case refusal.Retry():
		return u.Label() + " could not be checked for viruses. Try again later."
	}
	return u.Label() + " is too large to be checked for viruses."
}

// scanFault is the refusal for the page, which shows it beside the file.
func scanFault(refusal *filescan.RefusedError) string {
	switch {
	case refusal.Verdict == filescan.VerdictInfected:
		return epform.FaultVirus
	case refusal.Retry():
		return epform.FaultUnchecked
	}
	return epform.FaultUnscanned
}
