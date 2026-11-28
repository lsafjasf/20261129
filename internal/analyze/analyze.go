// Package analyze cross-checks an encrypted DCP manifest across three layers:
// media completeness, encrypted-asset key identifiers, and KDM recipient
// certificate targeting. It works solely on opaque identifiers and never
// inspects credential payloads.
package analyze

import (
	"errors"
	"fmt"

	"kdmaudit/internal/model"
)

// Run audits a package and returns a report plus a validation error when the
// manifest itself is malformed (distinguishable from audit failures).
func Run(pkg model.Package) (*Report, error) {
	if err := validateManifest(pkg); err != nil {
		return nil, err
	}

	report := &Report{
		PackageID: pkg.PackageID,
		Label:     pkg.Label,
	}

	report.Findings = append(report.Findings, checkMedia(pkg)...)
	report.MediaComplete = !hasSeverity(report.Findings, SeverityError)

	report.Findings = append(report.Findings, checkEncryption(pkg)...)
	report.EncryptedKeyCount = len(requiredKeyIDs(pkg))

	report.Findings = append(report.Findings, checkKDM(pkg)...)

	report.Impacts = buildImpacts(pkg)
	return report, nil
}

func validateManifest(pkg model.Package) error {
	if pkg.PackageID == "" {
		return errors.New("manifest invalid: packageId is empty")
	}
	if len(pkg.Assets) == 0 {
		return errors.New("manifest invalid: no assets declared")
	}
	seen := map[string]bool{}
	for _, a := range pkg.Assets {
		if a.ID == "" {
			return errors.New("manifest invalid: asset with empty id")
		}
		if seen[a.ID] {
			return fmt.Errorf("manifest invalid: duplicate asset id %q", a.ID)
		}
		seen[a.ID] = true
	}
	for _, reel := range pkg.Composition.Reels {
		for _, res := range reel.Resources {
			if !seen[res.AssetID] {
				return fmt.Errorf("manifest invalid: reel %q references unknown asset %q", reel.ID, res.AssetID)
			}
		}
	}
	return nil
}

func hasSeverity(findings []Finding, sev Severity) bool {
	for _, f := range findings {
		if f.Severity == sev {
			return true
		}
	}
	return false
}

func assetByID(pkg model.Package, id string) (model.Asset, bool) {
	for _, a := range pkg.Assets {
		if a.ID == id {
			return a, true
		}
	}
	return model.Asset{}, false
}

// requiredKeyIDs returns the deduplicated KeyIDs the KDM must deliver, taken
// from encrypted assets referenced by the composition.
func requiredKeyIDs(pkg model.Package) []string {
	seen := map[string]bool{}
	var out []string
	for _, reel := range pkg.Composition.Reels {
		for _, res := range reel.Resources {
			asset, ok := assetByID(pkg, res.AssetID)
			if !ok || !asset.Encrypted {
				continue
			}
			kid := asset.KeyId
			if kid == "" {
				kid = res.KeyId
			}
			if kid != "" && !seen[kid] {
				seen[kid] = true
				out = append(out, kid)
			}
		}
	}
	return out
}
