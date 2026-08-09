package domain

import (
	"errors"
	"fmt"
	"strings"
)

// UserDataDeletionTargetKind identifies an aggregate whose complete owned
// lineage a user may irreversibly erase.
type UserDataDeletionTargetKind string

const (
	UserDataDeletionProject UserDataDeletionTargetKind = "project"
	UserDataDeletionThread  UserDataDeletionTargetKind = "thread"
)

// UserDataDeletionTarget is the exact aggregate bound to deletion authority.
type UserDataDeletionTarget struct {
	ProjectID ProjectID
	ThreadID  ThreadID
}

// ProjectUserDataDeletionTarget binds deletion to one project identity.
func ProjectUserDataDeletionTarget(id ProjectID) UserDataDeletionTarget {
	return UserDataDeletionTarget{ProjectID: id}
}

// ThreadUserDataDeletionTarget binds deletion to one thread identity.
func ThreadUserDataDeletionTarget(id ThreadID) UserDataDeletionTarget {
	return UserDataDeletionTarget{ThreadID: id}
}

// Kind returns the one aggregate kind represented by the target.
func (target UserDataDeletionTarget) Kind() UserDataDeletionTargetKind {
	if !target.ProjectID.IsZero() && target.ThreadID.IsZero() {
		return UserDataDeletionProject
	}
	if target.ProjectID.IsZero() && !target.ThreadID.IsZero() {
		return UserDataDeletionThread
	}
	return ""
}

// ID returns the selected aggregate's typed identity as its durable spelling.
func (target UserDataDeletionTarget) ID() string {
	switch target.Kind() {
	case UserDataDeletionProject:
		return target.ProjectID.String()
	case UserDataDeletionThread:
		return target.ThreadID.String()
	default:
		return ""
	}
}

// ConfirmationText returns the exact acknowledgement required for a target.
func (target UserDataDeletionTarget) ConfirmationText() string {
	return "DELETE " + string(target.Kind()) + " " + target.ID()
}

// Validate rejects unbounded or unsupported deletion targets.
func (target UserDataDeletionTarget) Validate() error {
	if target.Kind() == "" {
		return fmt.Errorf("deletion target must contain exactly one project or thread identity")
	}
	return nil
}

// UserDataDeletionAuthority is one explicit, exact-scope authorization for an
// irreversible tombstone-then-purge operation. It carries no ambient or
// wildcard authority.
type UserDataDeletionAuthority struct {
	ID           string
	Target       UserDataDeletionTarget
	Confirmation string
}

// Validate requires a bounded identity and an exact target acknowledgement.
func (authority UserDataDeletionAuthority) Validate() error {
	if strings.TrimSpace(authority.ID) == "" {
		return errors.New("deletion authority ID must not be empty")
	}
	if len(authority.ID) > 255 {
		return errors.New("deletion authority ID exceeds 255 bytes")
	}
	if err := authority.Target.Validate(); err != nil {
		return err
	}
	if authority.Confirmation != authority.Target.ConfirmationText() {
		return errors.New("deletion confirmation does not exactly match the target")
	}
	return nil
}
