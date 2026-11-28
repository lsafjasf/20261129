package analyze

import "kdmaudit/internal/model"

// checkKDM audits recipient certificate identifiers and content-key delivery.
// Certificate fields are handled as opaque strings only.
func checkKDM(pkg model.Package) []Finding {
	var out []Finding

	if pkg.KDM.CPLID != "" && pkg.KDM.CPLID != pkg.Composition.ID {
		out = append(out, Finding{
			Severity: SeverityError,
			RuleCode: "kdm_cpl_mismatch",
			Layer:    "kdm",
			Message:  "KDM plan addresses a different CPL id than the package composition",
		})
	}

	projectors := map[string]model.Projector{}
	for _, p := range pkg.Projectors {
		projectors[p.ID] = p
	}

	required := requiredKeyIDs(pkg)
	seenRecipient := map[string]bool{}

	for _, recipient := range pkg.KDM.Recipients {
		if seenRecipient[recipient.ProjectorID] {
			out = append(out, Finding{
				Severity:    SeverityError,
				RuleCode:    "kdm_duplicate_recipient",
				Layer:       "kdm",
				ProjectorID: recipient.ProjectorID,
				Message:     "projector appears more than once in the KDM targeting plan",
			})
		}
		seenRecipient[recipient.ProjectorID] = true

		if recipient.CertThumbprint == "" {
			out = append(out, Finding{
				Severity:    SeverityError,
				RuleCode:    "kdm_recipient_cert_missing",
				Layer:       "kdm",
				ProjectorID: recipient.ProjectorID,
				Message:     "recipient entry lacks the certificate thumbprint needed to address a KDM",
			})
		} else if proj, ok := projectors[recipient.ProjectorID]; ok &&
			proj.CertThumbprint != "" && recipient.CertThumbprint != proj.CertThumbprint {
			out = append(out, Finding{
				Severity:    SeverityError,
				RuleCode:    "kdm_recipient_cert_mismatch",
				Layer:       "kdm",
				ProjectorID: recipient.ProjectorID,
				Message:     "KDM recipient thumbprint does not match the projector certificate on record",
			})
		}

		delivered := map[string]bool{}
		for _, kid := range recipient.DeliveredKeyIds {
			delivered[kid] = true
		}
		for _, kid := range required {
			if !delivered[kid] {
				out = append(out, Finding{
					Severity:    SeverityError,
					RuleCode:    "kdm_key_delivery_gap",
					Layer:       "kdm",
					ProjectorID: recipient.ProjectorID,
					KeyID:       kid,
					Message:     "recipient KDM does not wrap a key identifier required by the composition",
				})
			}
		}
	}

	for _, proj := range pkg.Projectors {
		if !proj.InRelease {
			continue
		}
		if !seenRecipient[proj.ID] {
			out = append(out, Finding{
				Severity:    SeverityError,
				RuleCode:    "kdm_recipient_missing",
				Layer:       "kdm",
				ProjectorID: proj.ID,
				Message:     "projector scheduled for release has no KDM recipient entry",
			})
		}
	}
	return out
}
