package analyze

import "fmt"

type Severity string

const (
	SeverityInfo    Severity = "info"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// Finding is one audit diagnostic. Codes are stable and documented in
// docs/design.md.
type Finding struct {
	Severity    Severity `json:"severity"`
	RuleCode    string   `json:"code"`
	Layer       string   `json:"layer"`
	Message     string   `json:"message"`
	AssetID     string   `json:"assetId,omitempty"`
	KeyID       string   `json:"keyId,omitempty"`
	ProjectorID string   `json:"projectorId,omitempty"`
}

func (f Finding) String() string {
	loc := f.Layer
	if f.AssetID != "" {
		loc += "/" + f.AssetID
	}
	if f.ProjectorID != "" {
		loc += "/" + f.ProjectorID
	}
	return fmt.Sprintf("[%s] %s (%s): %s", f.Severity, f.RuleCode, loc, f.Message)
}

// ProjectorImpact states whether one projector can decrypt every encrypted
// asset in the composition, and why not.
type ProjectorImpact struct {
	ProjectorID   string   `json:"projectorId"`
	Name          string   `json:"name"`
	Venue         string   `json:"venue"`
	CanDecrypt    bool     `json:"canDecrypt"`
	Reasons       []string `json:"reasons,omitempty"`
	MissingKeyIDs []string `json:"missingKeyIds,omitempty"`
}

// Report is the full audit result.
type Report struct {
	PackageID         string            `json:"packageId"`
	Label             string            `json:"label"`
	MediaComplete     bool              `json:"mediaComplete"`
	EncryptedKeyCount int               `json:"encryptedKeyCount"`
	Findings          []Finding         `json:"findings"`
	Impacts           []ProjectorImpact `json:"projectorImpacts"`
}

func (r *Report) hasErrors() bool {
	for _, f := range r.Findings {
		if f.Severity == SeverityError {
			return true
		}
	}
	return false
}
