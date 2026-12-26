//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3141: manage_resource extract of more than 50 members
// answers counts written, created, revised, renamed and skipped, the bytes,
// the folder and at most 10 members, and list on the folder shows every file;
// summary: false answers every member; an extract of more than 500 members
// answers a running job and extract with job reads its progress
// and then the summary. The threat model: a job is read only by the person
// who started it (another person's read is refused and names nothing of the
// extract), and an archive the extract would refuse is refused before any job
// starts, with nothing written.
//
// The same thresholds hold for an extract from a bucket prefix (from_bucket):
// past 50 objects it answers the summary naming the source, past 500 objects
// a job.
//
// Wire forms: manage_resource takes action, reference, path and job as
// strings, summary as a JSON boolean (true and false, the only forms the
// schema admits) and from_bucket as a JSON object of connection, bucket and
// prefix strings, sent as literal tools/call params; objects are seeded with
// s3_object put as in #2593.

const path3141 = "acceptance-3141"

// zip3141 is a zip of n small CSV members, each in one of a few folders.
func zip3141(t *testing.T, n int) []byte {
	t.Helper()
	entries := make([]issue1879Entry, 0, n)
	for i := range n {
		entries = append(entries, issue1879Entry{name: fmt.Sprintf("set-%d/Row_%04d.csv", i%4, i), body: fmt.Sprintf("n\n%d\n", i)})
	}
	return issue1879Zip(t, entries...)
}

// extract3141 extracts, and when the answer is a background job reads it
// until it ends, polling to a bound; it answers the final answer.
func extract3141(t *testing.T, c *client, args map[string]any) map[string]any {
	t.Helper()
	out := c.call("manage_resource", args)
	job := asString(out["job"])
	if job == "" {
		return out
	}
	for deadline := time.Now().Add(10 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		res, text, err := c.callRaw("manage_resource", map[string]any{"action": "extract", "job": job})
		if err != nil || res == nil || res.IsError {
			t.Fatalf("reading job %s: %v %s", job, err, text)
		}
		got := map[string]any{}
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("job %s answered %s", job, text)
		}
		if asString(got["status"]) != "running" {
			return got
		}
	}
	t.Fatalf("job %s still running after 10 minutes", job)
	return nil
}

// folderFiles3141 is every file filed under folder, at every depth, read with
// list a page at a time.
func folderFiles3141(t *testing.T, c *client, folder string) []map[string]any {
	t.Helper()
	all := []map[string]any{}
	for offset := 0; ; offset += 100 {
		out := c.call("manage_resource", map[string]any{"action": "list", "path": folder, "limit": 100, "offset": offset})
		page := asList(out["resources"])
		all = append(all, page...)
		if len(page) < 100 {
			return all
		}
	}
}

// cleanup3141 deletes every file under folder when the test ends, in a session
// of its own: thousands of files may take longer than what is left of c's.
func cleanup3141(t *testing.T, c *client, folder string) {
	t.Helper()
	t.Cleanup(func() {
		c := connectAtFor(t, c.base, c.apiKey, 5*time.Minute)
		files := folderFiles3141(t, c, folder)
		refs := make([]any, 0, len(files))
		for _, f := range files {
			refs = append(refs, asString(f["reference"]))
		}
		for start := 0; start < len(refs); start += 500 {
			_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "references": refs[start:min(start+500, len(refs))], "force": true})
		}
	})
}

// Criterion 1: an extract of a 200-member zip answers counts and at most 10
// member names, and list on the folder shows all 200 files.
func TestIssue3141_ManyMembersAnswerASummary(t *testing.T) {
	c := connect(t)
	folder := path3141 + "/two-hundred-" + unique1579()
	cleanup3141(t, c, folder)
	archive := issue1879Store(t, c, "two-hundred-"+unique1579()+".zip", zip3141(t, 200))
	out := c.call("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": folder})
	if asString(out["job"]) != "" {
		t.Fatalf("an extract of 200 members ran in the background: %v", out)
	}
	if asInt(out["written"]) != 200 || asInt(out["created"]) != 200 || asInt(out["revised"]) != 0 || asInt(out["skipped"]) != 0 {
		t.Errorf("the summary's counts are %v", out)
	}
	if asInt(out["renamed"]) != 200 {
		t.Errorf("every Row_NNNN.csv is filed as row_nnnn.csv, so 200 are renamed; the answer says %v", out["renamed"])
	}
	if members := asList(out["members"]); len(members) == 0 || len(members) > 10 {
		t.Errorf("the summary names %d members, want 1 to 10", len(members))
	}
	if asString(out["folder"]) != folder || asInt(out["bytes"]) == 0 {
		t.Errorf("the summary's folder and bytes are %v and %v", out["folder"], out["bytes"])
	}
	if msg := asString(out["message"]); !strings.Contains(msg, "manage_resource action=list path="+folder) {
		t.Errorf("the summary does not say how to list the rest: %s", msg)
	}
	raw, _ := json.Marshal(out)
	if len(raw) > 16<<10 {
		t.Errorf("the summary of 200 members is %d bytes", len(raw))
	}
	if got := folderFiles3141(t, c, folder); len(got) != 200 {
		t.Errorf("list on the folder shows %d files, want 200", len(got))
	}
}

// Criterion 2: summary false on a 5-member zip answers all 5 entries, and
// summary true on it answers the summary's counts.
func TestIssue3141_SummaryFalseAnswersEveryMember(t *testing.T) {
	c := connect(t)
	folder := path3141 + "/five-" + unique1579()
	cleanup3141(t, c, folder)
	archive := issue1879Store(t, c, "five-"+unique1579()+".zip", zip3141(t, 5))
	out := c.call("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": folder, "summary": false})
	members := asList(out["members"])
	if len(members) != 5 {
		t.Fatalf("summary=false answered %d members: %v", len(members), out)
	}
	for _, m := range members {
		if asString(m["reference"]) == "" || asString(m["member"]) == "" {
			t.Errorf("a member is answered without its reference: %v", m)
		}
	}
	again := c.call("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": folder, "summary": true, "if_exists": "replace"})
	if asInt(again["written"]) != 5 || asInt(again["revised"]) != 5 {
		t.Errorf("summary=true answered %v", again)
	}
}

// Criterion 3: an extract of more than 500 members answers a job within a
// few seconds; extract with job reads it, and once it ends answers the
// summary. Another person reading the job is refused and is told nothing of
// it.
func TestIssue3141_ALargeExtractRunsAsAJob(t *testing.T) {
	c := connect(t)
	folder := path3141 + "/job-" + unique1579()
	cleanup3141(t, c, folder)
	archive := issue1879Store(t, c, "job-"+unique1579()+".zip", zip3141(t, 1200))
	// The call answers with a running job, not the finished extract: the
	// members are filed after the answer.
	out := c.call("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": folder})
	job := asString(out["job"])
	if job == "" || asString(out["status"]) != "running" || asInt(out["members"]) != 1200 {
		t.Fatalf("an extract of 1,200 members answered %v", out)
	}

	peer := connectAs(t, devPeerAPIKey)
	res, text, err := peer.callRaw("manage_resource", map[string]any{"action": "extract", "job": job})
	if err != nil || res == nil || !res.IsError || !strings.Contains(text, "No extract of yours runs under job") {
		t.Errorf("another person reading the job: %v %s", err, text)
	}
	if strings.Contains(text, folder) || strings.Contains(text, "set-0") {
		t.Errorf("another person's refused read names the extract: %s", text)
	}

	var done map[string]any
	sawProgress := false
	for deadline := time.Now().Add(10 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		_, text, err := c.callRaw("manage_resource", map[string]any{"action": "extract", "job": job})
		if err != nil {
			t.Fatalf("reading the job: %v", err)
		}
		got := map[string]any{}
		_ = json.Unmarshal([]byte(text), &got)
		if asString(got["status"]) == "running" {
			sawProgress = sawProgress || strings.Contains(asString(got["message"]), "members written")
			continue
		}
		done = got
		break
	}
	if done == nil {
		t.Fatal("the job did not end within 10 minutes")
	}
	if asInt(done["written"]) != 1200 || len(asList(done["members"])) > 10 {
		t.Errorf("the finished job answered %v", done)
	}
	t.Logf("progress seen while running: %v", sawProgress)
	if got := folderFiles3141(t, c, folder); len(got) != 1200 {
		t.Errorf("list on the folder shows %d files, want 1200", len(got))
	}
}

// An archive the extract would refuse is refused at once, past the job
// threshold too, and nothing is written.
func TestIssue3141_ARefusedArchiveStartsNoJob(t *testing.T) {
	c := connect(t)
	folder := path3141 + "/refused-" + unique1579()
	entries := make([]issue1879Entry, 0, 601)
	for i := range 600 {
		entries = append(entries, issue1879Entry{name: fmt.Sprintf("ok/%d.csv", i), body: "a\n1\n"})
	}
	entries = append(entries, issue1879Entry{name: "../../outside.csv", body: "x"})
	archive := issue1879Store(t, c, "refused-"+unique1579()+".zip", issue1879Zip(t, entries...))
	res, text, err := c.callRaw("manage_resource", map[string]any{"action": "extract", "reference": archive, "path": folder})
	if err != nil || res == nil || !res.IsError || !strings.Contains(text, "climbs out of its folder") || !strings.Contains(text, "Nothing was written.") {
		t.Errorf("an unsafe archive of 601 members answered %v %s", err, text)
	}
	if got := folderFiles3141(t, c, folder); len(got) != 0 {
		t.Errorf("a refused extract left %d files", len(got))
	}
}

// bucket3141 seeds n small CSV objects under a fresh prefix of the dev
// business bucket and returns from_bucket naming them.
func bucket3141(t *testing.T, n int) map[string]any {
	t.Helper()
	objects := make(map[string][2]string, n)
	for i := range n {
		objects[fmt.Sprintf("set-%d/row_%04d.csv", i%4, i)] = [2]string{fmt.Sprintf("n\n%d\n", i), "text/csv"}
	}
	prefix := seed2593(t, objects)
	return map[string]any{"connection": issue1591Writable, "bucket": issue2593Bucket, "prefix": prefix}
}

// An extract of 60 objects from a bucket prefix answers the summary naming
// the source, and summary false answers every object.
func TestIssue3141_ABucketPrefixOfManyObjectsAnswersASummary(t *testing.T) {
	c := connect(t)
	from := bucket3141(t, 60)
	folder := path3141 + "/bucket-sixty-" + unique1579()
	cleanup3141(t, c, folder)
	out := c.call("manage_resource", map[string]any{"action": "extract", "path": folder, "from_bucket": from})
	if asInt(out["written"]) != 60 || len(asList(out["members"])) > 10 || asString(out["job"]) != "" {
		t.Fatalf("an extract of 60 objects answered %v", out)
	}
	if src := asString(out["source"]); !strings.Contains(src, "s3://"+issue2593Bucket+"/"+asString(from["prefix"])) {
		t.Errorf("the summary does not name the source: %q", src)
	}
	again := c.call("manage_resource", map[string]any{"action": "extract", "path": folder, "from_bucket": from, "summary": false, "if_exists": "replace"})
	if asInt(again["count"]) != 60 || len(asList(again["members"])) != 60 {
		t.Errorf("summary=false answered %d members, count %v", len(asList(again["members"])), again["count"])
	}
}

// An extract of more than 500 objects from a bucket prefix answers a job
// that is still running; the job ends with the summary and every object filed.
func TestIssue3141_ALargeBucketPrefixRunsAsAJob(t *testing.T) {
	c := connect(t)
	from := bucket3141(t, 520)
	folder := path3141 + "/bucket-job-" + unique1579()
	cleanup3141(t, c, folder)
	out := c.call("manage_resource", map[string]any{"action": "extract", "path": folder, "from_bucket": from})
	job := asString(out["job"])
	if job == "" || asInt(out["members"]) != 520 {
		t.Fatalf("an extract of 520 objects answered %v", out)
	}
	done := extract3141(t, c, map[string]any{"action": "extract", "job": job})
	if asInt(done["written"]) != 520 || len(asList(done["members"])) > 10 || asString(done["source"]) == "" {
		t.Errorf("the finished job answered %v", done)
	}
	if got := folderFiles3141(t, c, folder); len(got) != 520 {
		t.Errorf("list on the folder shows %d files, want 520", len(got))
	}
}
