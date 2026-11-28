package analyze

import "kdmaudit/internal/model"

// checkEncryption audits the encrypted MXF assets and the KeyIds the
// composition asks the KDM to address.
func checkEncryption(pkg model.Package) []Finding {
	var out []Finding

	for _, asset := range pkg.Assets {
		if !asset.Encrypted {
			continue
		}
		if asset.KeyId == "" {
			out = append(out, Finding{
				Severity: SeverityError,
				RuleCode: "encrypted_asset_keyid_missing",
				Layer:    "encryption",
				AssetID:  asset.ID,
				Message:  "encrypted essence has no KeyId; no KDM can target its content key",
			})
		}
	}

	for _, reel := range pkg.Composition.Reels {
		for _, res := range reel.Resources {
			asset, ok := assetByID(pkg, res.AssetID)
			if !ok || !asset.Encrypted {
				continue
			}
			if res.KeyId == "" {
				out = append(out, Finding{
					Severity: SeverityError,
					RuleCode: "cpl_resource_keyid_missing",
					Layer:    "encryption",
					AssetID:  asset.ID,
					Message:  "CPL resource declares no KeyId for encrypted essence",
				})
				continue
			}
			if asset.KeyId != "" && res.KeyId != asset.KeyId {
				out = append(out, Finding{
					Severity: SeverityError,
					RuleCode: "keyid_mismatch",
					Layer:    "encryption",
					AssetID:  asset.ID,
					KeyID:    res.KeyId,
					Message:  "CPL resource KeyId does not match MXF cryptographic descriptor KeyId",
				})
			}
		}
	}
	return out
}
