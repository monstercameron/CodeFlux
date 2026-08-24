package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/web/frontend/runmonitor"

	_ "modernc.org/sqlite"
)

// ladder is one observable run directory under .artifacts/ladder. Directory
// names carry the facts this tool needs -- 20260823T171059Z-isolated-rung-
// 157-663694119 -- so discovery reads names, not database contents; per-
// ladder liveness is decided from the file's modification time, which is
// cheap and cannot interfere with a writing harness.
type ladder struct {
	dir     string
	dbPath  string
	rung    int
	started time.Time
}

// ladderRoot is the only place this tool looks for runs, matching the
// repository rule that disposable run output lives under .artifacts.
const ladderRoot = ".artifacts/ladder"

const ladderStampLayout = "20060102T150405Z"

// liveWindow is how recent a database write must be for a ladder to be
// reported as live. It is deliberately generous: a model turn can take
// minutes without touching stage rows, and calling a live run dead would be
// exactly the kind of false report this project exists to prevent.
const liveWindow = 5 * time.Minute

func discoverLadders() ([]ladder, error) {
	entries, err := os.ReadDir(ladderRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var ladders []ladder
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ladder, err := parseLadderName(ladderRoot, entry.Name())
		if err != nil {
			// Unparseable directories are reported, not skipped silently:
			// a name this tool cannot read may still hold a real run.
			log.Printf("skipping %q: %v", entry.Name(), err)
			continue
		}
		if _, err := os.Stat(ladder.dbPath); err != nil {
			log.Printf("skipping %q: no codeflux.sqlite3", entry.Name())
			continue
		}
		ladders = append(ladders, ladder)
	}
	sort.Slice(ladders, func(a, b int) bool { return ladders[a].started.Before(ladders[b].started) })
	return ladders, nil
}

func parseLadderName(root, name string) (ladder, error) {
	parts := strings.Split(name, "-")
	if len(parts) < 5 || parts[2] != "rung" {
		return ladder{}, fmt.Errorf("unrecognized directory name shape")
	}
	started, err := time.Parse(ladderStampLayout, parts[0])
	if err != nil {
		return ladder{}, fmt.Errorf("parse timestamp: %w", err)
	}
	rung, err := strconv.Atoi(parts[3])
	if err != nil {
		return ladder{}, fmt.Errorf("parse rung: %w", err)
	}
	dir := filepath.Join(root, name)
	return ladder{
		dir:     dir,
		dbPath:  filepath.Join(dir, "codeflux.sqlite3"),
		rung:    rung,
		started: started,
	}, nil
}

// attachTarget names the run a launcher is about to create rather than one
// that already exists. run-rung.sh knows the rung number and the moment it
// started the harness, but not the random directory the harness will pick, so
// the monitor searches for the run instead of being handed a path. Rung and
// start time together are enough: a rung directory stamped at or after the
// launch cannot be an earlier pass of the same rung.
type attachTarget struct {
	rung    int
	since   time.Time
	timeout time.Duration
}

// parseAttachSince accepts the stamp a ladder directory already carries and
// the RFC3339 a script is more likely to produce, so a launcher can pass
// whichever it has. An empty value means "runs from now on", which is what a
// launcher wants when it stamps the moment it starts the harness.
func parseAttachSince(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Now().UTC(), nil
	}
	if stamped, err := time.Parse(ladderStampLayout, value); err == nil {
		return stamped, nil
	}
	moment, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is neither %s nor RFC3339", value, ladderStampLayout)
	}
	return moment.UTC(), nil
}

// find returns the newest ladder that satisfies the target, or ok=false while
// none exists yet. Discovery errors are returned rather than swallowed so a
// waiting monitor can say why it is still waiting.
func (target attachTarget) find() (ladder, bool, error) {
	ladders, err := discoverLadders()
	if err != nil {
		return ladder{}, false, err
	}
	var match ladder
	found := false
	for _, candidate := range ladders {
		if candidate.rung != target.rung || candidate.started.Before(target.since) {
			continue
		}
		// discoverLadders sorts oldest first, so the last match wins: a
		// relaunch inside one wait window is the run the operator meant.
		match = candidate
		found = true
	}
	return match, found, nil
}

// rungOfPath recovers the rung number from a database path for narration
// only. An operator may point -db at anything, so an unreadable name is
// reported as rung 0 rather than refused: a progress line with an unknown
// rung is still a progress line.
func rungOfPath(dbPath string) int {
	directory := filepath.Dir(dbPath)
	parsed, err := parseLadderName(filepath.Dir(directory), filepath.Base(directory))
	if err != nil {
		return 0
	}
	return parsed.rung
}

// describe is what the waiting monitor tells a reader who opened the page
// before the harness wrote anything.
func (target attachTarget) describe() string {
	return fmt.Sprintf("Waiting for rung %d to start writing (launched %s). This view attaches itself as soon as the run's database exists.",
		target.rung, target.since.Local().Format("15:04:05"))
}

// isLive reports whether the ladder's database was modified recently enough
// to be an actively written run.
func (l ladder) isLive() bool {
	info, err := os.Stat(l.dbPath)
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) < liveWindow
}

// endedForFollow reports when an opted-in monitor may leave this rung. A
// durable terminal run state wins immediately; a stale database with no
// terminal transition is treated as abandoned so a crashed harness cannot pin
// the monitor forever.
func (l ladder) endedForFollow() bool {
	db, err := sql.Open("sqlite", "file:"+l.dbPath+"?mode=ro&_pragma=busy_timeout(3000)")
	if err == nil {
		defer db.Close()
		var state string
		if queryErr := db.QueryRow(`
			SELECT state FROM runs
			 ORDER BY created_at_unix_micros DESC LIMIT 1`).Scan(&state); queryErr == nil {
			switch state {
			case "completed", "failed", "cancelled", "recovery-required":
				return true
			}
		}
	}
	return !l.isLive()
}

// attemptSummary reads the newest attempt and its recorded-stage count with
// one tiny read-only query each. It exists so `-list` can say where every
// ladder got to, not just that it exists.
func (l ladder) attemptSummary() (attempt uint64, stages int, err error) {
	db, err := sql.Open("sqlite", "file:"+l.dbPath+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	if err := db.QueryRow(`
		SELECT COALESCE(MAX(attempt), 0),
		       (SELECT COUNT(*) FROM pipeline_stage_records
		         WHERE attempt = (SELECT MAX(attempt) FROM pipeline_stage_records))
		  FROM pipeline_stage_records
	`).Scan(&attempt, &stages); err != nil {
		return 0, 0, err
	}
	return attempt, stages, nil
}

// listLadders prints every discovered ladder, newest last, with liveness and
// progress, and names which one -latest would select.
func listLadders() error {
	ladders, err := discoverLadders()
	if err != nil {
		return err
	}
	if len(ladders) == 0 {
		fmt.Println("no ladders found under", ladderRoot)
		return nil
	}
	fmt.Printf("%d ladders under %s, oldest first:\n\n", len(ladders), ladderRoot)
	for i, l := range ladders {
		selected := ""
		if i == len(ladders)-1 {
			selected = "  <-- -latest selects this"
		}
		state := "done?"
		if l.isLive() {
			state = "LIVE"
		}
		attempt, stages, err := l.attemptSummary()
		progress := "?"
		if err == nil {
			progress = fmt.Sprintf("attempt %d · %d stages", attempt, stages)
		} else {
			progress = "unreadable: " + err.Error()
		}
		fmt.Printf("%2d. rung %-4d %s  %-6s %s%s\n",
			i+1, l.rung, l.started.Format("01-02 15:04"), state, progress, selected)
		fmt.Printf("    %s\n", l.dir)
	}
	return nil
}

// runRefsFor builds the run picker beside the monitor: every discovered
// ladder, which one is being watched, and which are still being written.
func runRefsFor(ladders []ladder, selected ladder) []runmonitor.RunRef {
	refs := make([]runmonitor.RunRef, 0, len(ladders))
	for _, l := range ladders {
		refs = append(refs, runmonitor.RunRef{
			ID:       filepath.Base(l.dir),
			Label:    fmt.Sprintf("rung %d · %s", l.rung, l.started.Format("01-02 15:04")),
			Selected: l.dbPath == selected.dbPath,
			Live:     l.isLive(),
		})
	}
	return refs
}

// ladderByID resolves only identities emitted by runRefsFor. It deliberately
// compares against the discovered directory basename rather than joining
// browser input onto ladderRoot, so path traversal is not an input shape.
func ladderByID(ladders []ladder, identity string) (ladder, bool) {
	if identity == "" || filepath.Base(identity) != identity {
		return ladder{}, false
	}
	for _, candidate := range ladders {
		if filepath.Base(candidate.dir) == identity {
			return candidate, true
		}
	}
	return ladder{}, false
}

// currentLadders refreshes the inventory while preserving the caller's
// selected artifact in the picker. The newest candidate is returned
// separately so a watcher in follow-live mode can advance to it. Discovery
// is cheap (directory names and one stat each), so the watcher can keep the
// choices current even while a historical artifact remains pinned.
func currentLadders(currentDBPath string) (newest, selected ladder, refs []runmonitor.RunRef, differs bool, ok bool) {
	ladders, err := discoverLadders()
	if err != nil || len(ladders) == 0 {
		return ladder{}, ladder{}, nil, false, false
	}
	newest = ladders[len(ladders)-1]
	selected = newest
	for _, candidate := range ladders {
		if candidate.dbPath == currentDBPath {
			selected = candidate
			break
		}
	}
	return newest, selected, runRefsFor(ladders, selected), newest.dbPath != currentDBPath, true
}

func runRefsDiffer(left, right []runmonitor.RunRef) bool {
	if len(left) != len(right) {
		return true
	}
	for index := range left {
		if left[index] != right[index] {
			return true
		}
	}
	return false
}
