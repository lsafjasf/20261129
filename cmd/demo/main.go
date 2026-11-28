// Command demo drives the drm session state machine through a scripted live
// key-rotation scenario, including out-of-order signaling, stale-key
// rejection and a license that expires while playback is paused.
package main

import (
	"bytes"
	"fmt"
	"time"

	"livedrm/drm"
)

func main() {
	clock := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	advance := func(d time.Duration) { clock = clock.Add(d) }

	key1 := drm.KeyID{1}
	key2 := drm.KeyID{2}
	secret1 := bytes.Repeat([]byte{0xA1}, 16)
	secret2 := bytes.Repeat([]byte{0xB2}, 16)
	keys := map[drm.KeyID][]byte{key1: secret1, key2: secret2}

	session := drm.NewSession()
	must(session.Start())
	fmt.Println("session: Idle -> Playing")

	// ---- Epoch 1: all three planes in canonical order. ----
	must(session.AnnounceRotation(1))
	must(session.ObservePSSH(1, drm.PSSHBox{KeyIDs: []drm.KeyID{key1}, Raw: []byte("pssh-e1")}))
	must(session.ObserveSampleGroup(drm.SampleGroup{Epoch: 1, KeyID: key1}))
	must(session.InstallLicense(drm.License{
		Epoch: 1, KeyID: key1,
		NotBefore: clock.Add(-time.Minute), NotAfter: clock.Add(time.Hour),
	}))
	playSample(session, keys, 0, 1, key1, []byte("epoch-1 fragment A"), clock)
	playSample(session, keys, 1, 1, key1, []byte("epoch-1 fragment B"), clock)

	advance(30 * time.Minute)

	// ---- Epoch 2: sample group lands BEFORE the PSSH (out of order). ----
	fmt.Println("\n-- rotation to epoch 2, sample group arrives before PSSH --")
	must(session.ObserveSampleGroup(drm.SampleGroup{Epoch: 2, KeyID: key2}))
	printPhase(session, 2, clock)
	// License server responds before the PSSH box shows up.
	must(session.InstallLicense(drm.License{
		Epoch: 2, KeyID: key2,
		NotBefore: clock.Add(-time.Minute), NotAfter: clock.Add(time.Hour),
	}))
	must(session.AnnounceRotation(2))

	// Stale metadata: an epoch-2 sample still tagged with the epoch-1 key.
	fmt.Println("\n-- stale key attack / reordered buffer metadata --")
	iv := bytes.Repeat([]byte{0x11}, 16)
	ct, err := drm.AESCTR(secret2, iv, []byte("epoch-2 fragment A"))
	must(err)
	err = session.SubmitSample(drm.Sample{Sequence: 0, Epoch: 2, KeyID: key1, Ciphertext: ct, IV: iv}, clock)
	fmt.Printf("epoch-2 sample tagged with old key -> %v\n", err)

	// PSSH finally arrives and reconciles the parked sample group.
	must(session.ObservePSSH(2, drm.PSSHBox{KeyIDs: []drm.KeyID{key2}, Raw: []byte("pssh-e2")}))
	printPhase(session, 2, clock)
	playSample(session, keys, 0, 2, key2, []byte("epoch-2 fragment A"), clock)

	advance(20 * time.Minute)

	// ---- Pause, then the epoch-2 license lapses while paused. ----
	fmt.Println("\n-- playback paused; license expires during the pause --")
	must(session.Pause(clock))
	advance(2 * time.Hour)
	err = session.Resume(clock)
	fmt.Printf("resume with lapsed license -> %v (state stays %s)\n", err, session.State())

	// Renewal from the license server re-arms epoch 2.
	must(session.InstallLicense(drm.License{
		Epoch: 2, KeyID: key2,
		NotBefore: clock.Add(-time.Minute), NotAfter: clock.Add(time.Hour),
	}))
	must(session.Resume(clock))
	fmt.Printf("renewal installed, resume -> state %s\n", session.State())
	playSample(session, keys, 1, 2, key2, []byte("epoch-2 fragment B"), clock)

	session.Stop()
	fmt.Println("\nsession stopped; final snapshot:")
	snap := session.Snapshot(clock)
	for _, e := range snap.Epochs {
		fmt.Printf("  epoch %d: phase=%s pssh=%t group=%t license=%t live=%t\n",
			e.Epoch, e.Phase, e.HasPSSH, e.HasGroup, e.HasLicense, e.LicenseLive)
	}
}

// playSample gates a sample through the state machine and, only on approval,
// performs the AES-CTR transform with the licensed key.
func playSample(s *drm.Session, keys map[drm.KeyID][]byte, seq uint64, epoch drm.EpochID, kid drm.KeyID, plain []byte, now time.Time) {
	iv := bytes.Repeat([]byte{byte(seq + 1)}, 16)
	ct, err := drm.AESCTR(keys[kid], iv, plain)
	must(err)
	sample := drm.Sample{Sequence: seq, Epoch: epoch, KeyID: kid, Ciphertext: ct, IV: iv}
	if err := s.SubmitSample(sample, now); err != nil {
		fmt.Printf("epoch %d seq %d REJECTED: %v\n", epoch, seq, err)
		return
	}
	out, err := drm.AESCTR(keys[kid], iv, ct)
	must(err)
	fmt.Printf("epoch %d seq %d decrypted ok: %q\n", epoch, seq, out)
}

func printPhase(s *drm.Session, epoch drm.EpochID, now time.Time) {
	fmt.Printf("epoch %d reconciliation phase: %s\n", epoch, s.PhaseAt(epoch, now))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
