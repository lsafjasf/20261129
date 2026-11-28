package analyze

import "kdmaudit/internal/model"

// checkMedia verifies every declared asset against PKL size/hash records.
// These are the checks that still pass ("media complete") even when the KDM
// targeting is broken.
func checkMedia(pkg model.Package) []Finding {
	var out []Finding
	referenced := map[string]bool{}
	for _, reel := range pkg.Composition.Reels {
		for _, res := range reel.Resources {
			referenced[res.AssetID] = true
		}
	}

	for _, asset := range pkg.Assets {
		if asset.ActualSize != 0 && asset.ActualSize != asset.Size {
			out = append(out, Finding{
				Severity: SeverityError,
				RuleCode: "media_size_mismatch",
				Layer:    "media",
				AssetID:  asset.ID,
				Message:  "on-disk size differs from PKL declaration",
			})
		}
		if asset.ActualHash != "" && asset.ActualHash != asset.PackedHash {
			out = append(out, Finding{
				Severity: SeverityError,
				RuleCode: "media_hash_mismatch",
				Layer:    "media",
				AssetID:  asset.ID,
				Message:  "computed hash differs from PKL packed hash",
			})
		}
		if referenced[asset.ID] && asset.PackedHash == "" {
			out = append(out, Finding{
				Severity: SeverityError,
				RuleCode: "media_hash_declaration_missing",
				Layer:    "media",
				AssetID:  asset.ID,
				Message:  "composition asset has no PKL hash declaration",
			})
		}
	}

	for id := range referenced {
		if _, ok := assetByID(pkg, id); !ok {
			out = append(out, Finding{
				Severity: SeverityError,
				RuleCode: "media_asset_missing",
				Layer:    "media",
				AssetID:  id,
				Message:  "composition references an asset absent from ASSETMAP",
			})
		}
	}

	if len(out) == 0 {
		out = append(out, Finding{
			Severity: SeverityInfo,
			RuleCode: "media_complete",
			Layer:    "media",
			Message:  "all packaged assets present with matching size and hash",
		})
	}
	return out
}
