package codexmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"codeflux.dev/codeflux/internal/providers"
)

const (
	PromptAuditRootEnvironment     = "CODEFLUX_PROMPT_AUDIT_ROOT"
	PromptAuditNewTurnsEnvironment = "CODEFLUX_PROMPT_AUDIT_NEW_TURNS"
)

var ErrPromptAuditBoundary = errors.New("prompt audit stopped before the next unseen provider turn")

// PromptAudit advances a live run by a bounded number of previously unseen
// prompts. Successful earlier turns are replayed by exact prompt/schema/model
// digest, so each pass can inspect one new boundary without repaying for or
// changing the already-reviewed decisions before it.
type PromptAudit struct {
	Directory       string
	MaximumNewTurns uint32

	mutex    sync.Mutex
	newTurns uint32
}

type promptAuditRecord struct {
	Success      bool            `json:"success"`
	Model        string          `json:"model"`
	Effort       string          `json:"effort"`
	Usage        providers.Usage `json:"usage"`
	KeyPolicy    string          `json:"key_policy"`
	PromptSHA256 string          `json:"provider_prompt_sha256"`
}

// PromptAuditFromEnvironment returns nil outside an explicitly requested
// local audit. The directory is required to live beneath this repository's
// .artifacts root by the caller that configures the ladder.
func PromptAuditFromEnvironment() (*PromptAudit, error) {
	root := strings.TrimSpace(os.Getenv(PromptAuditRootEnvironment))
	if root == "" {
		return nil, nil
	}
	maximum := uint64(1)
	if raw := strings.TrimSpace(os.Getenv(PromptAuditNewTurnsEnvironment)); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("%s must be a non-negative integer",
				PromptAuditNewTurnsEnvironment)
		}
		maximum = parsed
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve prompt audit root: %w", err)
	}
	artifactRoot, err := repositoryArtifactRoot()
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(artifactRoot, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s must name a child of %s",
			PromptAuditRootEnvironment, artifactRoot)
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, fmt.Errorf("create prompt audit root: %w", err)
	}
	return &PromptAudit{Directory: absolute, MaximumNewTurns: uint32(maximum)}, nil
}

func repositoryArtifactRoot() (string, error) {
	current, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if information, statErr := os.Stat(filepath.Join(current, "go.mod")); statErr == nil && !information.IsDir() {
			return filepath.Join(current, ".artifacts"), nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", errors.New("locate repository root for prompt audit artifacts")
		}
		current = parent
	}
}

func (audit *PromptAudit) key(prompt, schema []byte, model, effort string) string {
	digest := sha256.New()
	for _, value := range [][]byte{auditPromptIdentity(prompt), schema, []byte(model), []byte(effort)} {
		_, _ = digest.Write(value)
		_, _ = digest.Write([]byte{0})
	}
	return hex.EncodeToString(digest.Sum(nil))
}

var memoryRevisionIdentityPattern = regexp.MustCompile(`\bmrv_[0-9a-fA-F-]+\b`)

// auditPromptIdentity removes only generated memory revision identifiers from
// the replay key. Fresh isolated runs assign new IDs to the same versioned
// preventive statements; treating those IDs as prompt meaning would repay and
// re-review every earlier boundary. The redacted statement, path, ordering,
// task, schema, model, and effort remain in the key, so any substantive prompt
// change still invalidates replay.
func auditPromptIdentity(prompt []byte) []byte {
	const marker = "\n\nCODEFLUX_OBSERVATION_JSON:\n"
	parts := strings.SplitN(string(prompt), marker, 2)
	if len(parts) != 2 {
		return prompt
	}
	var envelope promptEnvelope
	if json.Unmarshal([]byte(parts[1]), &envelope) != nil {
		return prompt
	}
	for index := range envelope.RepositoryContext {
		content := memoryRevisionIdentityPattern.ReplaceAllString(
			envelope.RepositoryContext[index].ContentRedacted, "mrv_<generated>")
		envelope.RepositoryContext[index].ContentRedacted = content
		digest := sha256.Sum256([]byte(content))
		envelope.RepositoryContext[index].ContentSHA256 = hex.EncodeToString(digest[:])
	}
	canonical, err := json.Marshal(envelope)
	if err != nil {
		return prompt
	}
	return []byte(parts[0] + marker + string(canonical))
}

func (audit *PromptAudit) load(
	prompt, schema []byte,
	model, effort string,
) ([]byte, []byte, providers.Usage, string, bool) {
	if audit == nil {
		return nil, nil, providers.Usage{}, "", false
	}
	directory := filepath.Join(audit.Directory, audit.key(prompt, schema, model, effort))
	metadata, err := os.ReadFile(filepath.Join(directory, "metadata.json"))
	if err != nil {
		return nil, nil, providers.Usage{}, "", false
	}
	var record promptAuditRecord
	if json.Unmarshal(metadata, &record) != nil || !record.Success ||
		record.Model != model || record.Effort != effort {
		return nil, nil, providers.Usage{}, "", false
	}
	reply, err := readBounded(filepath.Join(directory, "reply.json"), maximumReplyBytes)
	if err != nil {
		return nil, nil, providers.Usage{}, "", false
	}
	events, err := readBounded(filepath.Join(directory, "events.jsonl"), 4<<20)
	if err != nil {
		return nil, nil, providers.Usage{}, "", false
	}
	return reply, events, record.Usage, record.PromptSHA256, true
}

func (audit *PromptAudit) reserve() bool {
	if audit == nil {
		return true
	}
	audit.mutex.Lock()
	defer audit.mutex.Unlock()
	if audit.newTurns >= audit.MaximumNewTurns {
		return false
	}
	audit.newTurns++
	return true
}

func (audit *PromptAudit) store(
	ctx context.Context,
	prompt, schema, reply, events []byte,
	model, effort string,
	usage providers.Usage,
	success bool,
) error {
	if audit == nil {
		return nil
	}
	select {
	case <-ctx.Done():
		// Audit evidence must survive the provider context that just ended.
	default:
	}
	directory := filepath.Join(audit.Directory, audit.key(prompt, schema, model, effort))
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	files := []struct {
		name string
		body []byte
	}{
		{"prompt.txt", prompt}, {"schema.json", schema},
		{"events.jsonl", events}, {"reply.json", reply},
	}
	for _, file := range files {
		if len(file.body) == 0 && file.name == "reply.json" {
			continue
		}
		if err := os.WriteFile(filepath.Join(directory, file.name), file.body, 0o600); err != nil {
			return err
		}
	}
	metadata, err := json.Marshal(promptAuditRecord{
		Success: success, Model: model, Effort: effort, Usage: usage,
		KeyPolicy:    "semantic-redacted-v1",
		PromptSHA256: func() string { sum := sha256.Sum256(prompt); return hex.EncodeToString(sum[:]) }(),
	})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(directory, "metadata.json"), metadata, 0o600)
}
