package domain

import "testing"

func TestUserDataDeletionAuthorityIsExactAndBounded(t *testing.T) {
	projectID, err := ParseProjectID("prj_01890f3c-4a00-7abc-8def-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	target := ProjectUserDataDeletionTarget(projectID)
	valid := UserDataDeletionAuthority{
		ID: "delete-project-900", Target: target, Confirmation: target.ConfirmationText(),
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid authority: %v", err)
	}
	checks := []struct {
		name   string
		mutate func(*UserDataDeletionAuthority)
	}{
		{"empty authority", func(value *UserDataDeletionAuthority) { value.ID = "" }},
		{"mixed target", func(value *UserDataDeletionAuthority) {
			value.Target.ThreadID, _ = ParseThreadID("thr_01890f3c-4a00-7abc-8def-0123456789ac")
		}},
		{"forged confirmation", func(value *UserDataDeletionAuthority) { value.Confirmation += " " }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			candidate := valid
			check.mutate(&candidate)
			if err := candidate.Validate(); err == nil {
				t.Fatal("invalid deletion authority was accepted")
			}
		})
	}
}
