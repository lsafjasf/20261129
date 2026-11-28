package analyze

import "kdmaudit/internal/model"

// buildImpacts decides, per in-release projector, whether it can decrypt every
// encrypted asset. The decision uses only identifier presence/matching.
func buildImpacts(pkg model.Package) []ProjectorImpact {
	required := requiredKeyIDs(pkg)

	recipients := map[string]model.Recipient{}
	for _, r := range pkg.KDM.Recipients {
		recipients[r.ProjectorID] = r
	}

	var impacts []ProjectorImpact
	for _, proj := range pkg.Projectors {
		if !proj.InRelease {
			continue
		}
		impact := ProjectorImpact{
			ProjectorID: proj.ID,
			Name:        proj.Name,
			Venue:       proj.Venue,
			CanDecrypt:  true,
		}

		recipient, hasRecipient := recipients[proj.ID]
		if !hasRecipient {
			impact.CanDecrypt = false
			impact.Reasons = append(impact.Reasons, "no KDM recipient entry for this projector")
			impact.MissingKeyIDs = append(impact.MissingKeyIDs, required...)
			impacts = append(impacts, impact)
			continue
		}

		if recipient.CertThumbprint == "" {
			impact.CanDecrypt = false
			impact.Reasons = append(impact.Reasons, "recipient certificate thumbprint missing; KDM cannot be targeted")
		} else if proj.CertThumbprint != "" && recipient.CertThumbprint != proj.CertThumbprint {
			impact.CanDecrypt = false
			impact.Reasons = append(impact.Reasons, "recipient thumbprint does not match projector certificate on record")
		}

		delivered := map[string]bool{}
		for _, kid := range recipient.DeliveredKeyIds {
			delivered[kid] = true
		}
		for _, kid := range required {
			if !delivered[kid] {
				impact.CanDecrypt = false
				impact.MissingKeyIDs = append(impact.MissingKeyIDs, kid)
			}
		}
		if len(impact.MissingKeyIDs) > 0 {
			impact.Reasons = append(impact.Reasons, "KDM does not deliver all content keys required by the CPL")
		}

		impacts = append(impacts, impact)
	}
	return impacts
}
