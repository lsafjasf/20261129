package analyze

import (
	"testing"

	"kdmaudit/internal/model"
)

func findRule(findings []Finding, code string) *Finding {
	for i := range findings {
		if findings[i].RuleCode == code {
			return &findings[i]
		}
	}
	return nil
}

func TestMediaCompleteButKDMRecipientCertMissing(t *testing.T) {
	pkg := model.Package{
		PackageID: "pkg-1",
		Assets: []model.Asset{
			{ID: "v", File: "v.mxf", Kind: "mxf.video", Size: 100, ActualSize: 100,
				PackedHash: "h1", ActualHash: "h1", Encrypted: true, KeyId: "kid-1"},
		},
		Composition: model.CPL{
			ID: "cpl-1",
			Reels: []model.Reel{{
				ID:        "r1",
				Resources: []model.Resource{{AssetID: "v", KeyId: "kid-1"}},
			}},
		},
		KDM: model.KDMPlan{
			ID:    "kdm-1",
			CPLID: "cpl-1",
			Recipients: []model.Recipient{{
				ProjectorID:     "p1",
				DeliveredKeyIds: []string{"kid-1"},
			}},
		},
		Projectors: []model.Projector{{
			ID: "p1", Name: "Hall 1", Venue: "V", InRelease: true,
			CertThumbprint: "tp-1",
		}},
	}

	report, err := Run(pkg)
	if err != nil {
		t.Fatalf("unexpected manifest error: %v", err)
	}
	if !report.MediaComplete {
		t.Fatal("media must report complete when hashes and sizes match")
	}
	if f := findRule(report.Findings, "kdm_recipient_cert_missing"); f == nil {
		t.Fatal("expected kdm_recipient_cert_missing finding")
	}
	if len(report.Impacts) != 1 || report.Impacts[0].CanDecrypt {
		t.Fatal("projector p1 must be blocked from decrypting")
	}
	if report.EncryptedKeyCount != 1 {
		t.Fatalf("encrypted key count = %d, want 1", report.EncryptedKeyCount)
	}
}

func TestEncryptionLayerKeyIDDefects(t *testing.T) {
	pkg := model.Package{
		PackageID: "pkg-2",
		Assets: []model.Asset{
			{ID: "a-missing", Kind: "mxf.video", Size: 10, PackedHash: "h",
				ActualHash: "h", Encrypted: true},
			{ID: "a-mismatch", Kind: "mxf.audio", Size: 10, PackedHash: "h",
				ActualHash: "h", Encrypted: true, KeyId: "kid-real"},
		},
		Composition: model.CPL{
			ID: "cpl-2",
			Reels: []model.Reel{{
				ID: "r1",
				Resources: []model.Resource{
					{AssetID: "a-missing"},
					{AssetID: "a-mismatch", KeyId: "kid-other"},
				},
			}},
		},
		KDM: model.KDMPlan{ID: "k", CPLID: "cpl-2"},
	}

	report, err := Run(pkg)
	if err != nil {
		t.Fatalf("unexpected manifest error: %v", err)
	}
	if f := findRule(report.Findings, "encrypted_asset_keyid_missing"); f == nil {
		t.Error("expected encrypted_asset_keyid_missing")
	}
	if f := findRule(report.Findings, "cpl_resource_keyid_missing"); f == nil {
		t.Error("expected cpl_resource_keyid_missing")
	}
	if f := findRule(report.Findings, "keyid_mismatch"); f == nil {
		t.Error("expected keyid_mismatch")
	}
}

func TestCertMismatchAndMissingRecipient(t *testing.T) {
	pkg := model.Package{
		PackageID: "pkg-3",
		Assets: []model.Asset{
			{ID: "v", Kind: "mxf.video", Size: 1, PackedHash: "h", ActualHash: "h",
				Encrypted: true, KeyId: "kid-1"},
		},
		Composition: model.CPL{
			ID: "cpl-3",
			Reels: []model.Reel{{
				ID: "r1", Resources: []model.Resource{{AssetID: "v", KeyId: "kid-1"}},
			}},
		},
		KDM: model.KDMPlan{
			ID: "k", CPLID: "cpl-3",
			Recipients: []model.Recipient{{
				ProjectorID: "p1", CertThumbprint: "tp-wrong",
				DeliveredKeyIds: []string{"kid-1"},
			}},
		},
		Projectors: []model.Projector{
			{ID: "p1", Name: "H1", Venue: "V", CertThumbprint: "tp-real", InRelease: true},
			{ID: "p2", Name: "H2", Venue: "V", CertThumbprint: "tp-2", InRelease: true},
		},
	}

	report, err := Run(pkg)
	if err != nil {
		t.Fatalf("unexpected manifest error: %v", err)
	}
	if f := findRule(report.Findings, "kdm_recipient_cert_mismatch"); f == nil {
		t.Error("expected kdm_recipient_cert_mismatch")
	}
	if f := findRule(report.Findings, "kdm_recipient_missing"); f == nil {
		t.Error("expected kdm_recipient_missing")
	}
	byID := map[string]ProjectorImpact{}
	for _, impact := range report.Impacts {
		byID[impact.ProjectorID] = impact
	}
	for _, id := range []string{"p1", "p2"} {
		impact, ok := byID[id]
		if !ok {
			t.Fatalf("missing impact for %s", id)
		}
		if impact.CanDecrypt {
			t.Errorf("%s must be blocked", id)
		}
	}
}

func TestHealthyPackageHasNoErrors(t *testing.T) {
	pkg := model.Package{
		PackageID: "pkg-4",
		Assets: []model.Asset{
			{ID: "v", Kind: "mxf.video", Size: 1, PackedHash: "h", ActualHash: "h",
				Encrypted: true, KeyId: "kid-1"},
		},
		Composition: model.CPL{
			ID: "cpl-4",
			Reels: []model.Reel{{
				ID: "r1", Resources: []model.Resource{{AssetID: "v", KeyId: "kid-1"}},
			}},
		},
		KDM: model.KDMPlan{
			ID: "k", CPLID: "cpl-4",
			Recipients: []model.Recipient{{
				ProjectorID: "p1", CertThumbprint: "tp-1",
				DeliveredKeyIds: []string{"kid-1"},
			}},
		},
		Projectors: []model.Projector{{
			ID: "p1", CertThumbprint: "tp-1", InRelease: true,
		}},
	}

	report, err := Run(pkg)
	if err != nil {
		t.Fatalf("unexpected manifest error: %v", err)
	}
	if !report.MediaComplete {
		t.Error("media should be complete")
	}
	for _, f := range report.Findings {
		if f.Severity == SeverityError {
			t.Errorf("healthy package produced error finding: %s", f.RuleCode)
		}
	}
	if len(report.Impacts) != 1 || !report.Impacts[0].CanDecrypt {
		t.Error("projector should decrypt everything")
	}
}

func TestInvalidManifestRejected(t *testing.T) {
	if _, err := Run(model.Package{PackageID: "x"}); err == nil {
		t.Error("empty asset list must be rejected as invalid manifest")
	}
}

func TestProjectorOutsideReleaseExcluded(t *testing.T) {
	pkg := model.Package{
		PackageID: "pkg-5",
		Assets: []model.Asset{
			{ID: "v", Kind: "mxf.video", Size: 1, PackedHash: "h", ActualHash: "h",
				Encrypted: true, KeyId: "kid-1"},
		},
		Composition: model.CPL{
			ID: "cpl-5",
			Reels: []model.Reel{{
				ID: "r1", Resources: []model.Resource{{AssetID: "v", KeyId: "kid-1"}},
			}},
		},
		KDM: model.KDMPlan{ID: "k", CPLID: "cpl-5"},
		Projectors: []model.Projector{{
			ID: "p-off", InRelease: false, CertThumbprint: "tp",
		}},
	}
	report, err := Run(pkg)
	if err != nil {
		t.Fatalf("unexpected manifest error: %v", err)
	}
	if len(report.Impacts) != 0 {
		t.Fatalf("projectors outside the release must not appear, got %d", len(report.Impacts))
	}
}
