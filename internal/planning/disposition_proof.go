package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
)

// DerivedDisposition retains readable evidence while binding it to machine
// identities and a deterministic derivation rule. This keeps prose useful to
// operators without using prose as the proof identity.
func DerivedDisposition(nodeID, inputID string, kind DispositionKind, outputIDs []string, evidence string, sourceIDs []string, ruleID string) Disposition {
	disposition := Disposition{
		PhaseNodeID: nodeID, InputObligationID: inputID, Kind: kind,
		OutputObligationIDs: append([]string(nil), outputIDs...), Evidence: evidence,
		EvidenceSourceIDs: append([]string(nil), sourceIDs...), DerivationRuleID: ruleID,
	}
	slices.Sort(disposition.OutputObligationIDs)
	slices.Sort(disposition.EvidenceSourceIDs)
	disposition.ProofSHA256 = dispositionProofSHA(disposition)
	return disposition
}

func validateDispositionProof(disposition Disposition) error {
	hasProof := disposition.DerivationRuleID != "" || disposition.ProofSHA256 != "" || len(disposition.EvidenceSourceIDs) != 0
	if !hasProof {
		return nil // retained legacy graph
	}
	if cleanID(disposition.DerivationRuleID) == "" || len(disposition.EvidenceSourceIDs) == 0 ||
		hasDuplicateStrings(disposition.EvidenceSourceIDs) || !validPromotionDigest(disposition.ProofSHA256) ||
		disposition.ProofSHA256 != dispositionProofSHA(disposition) {
		return errors.New("planning disposition proof is invalid")
	}
	return nil
}

func dispositionProofSHA(disposition Disposition) string {
	outputIDs := sortedCopy(disposition.OutputObligationIDs)
	sourceIDs := sortedCopy(disposition.EvidenceSourceIDs)
	body, _ := json.Marshal(struct {
		NodeID, InputID, Kind, RuleID string
		OutputIDs, SourceIDs          []string
	}{disposition.PhaseNodeID, disposition.InputObligationID, string(disposition.Kind), disposition.DerivationRuleID, outputIDs, sourceIDs})
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
