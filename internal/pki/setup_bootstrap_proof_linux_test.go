//go:build linux

package pki

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	setupProofTestOperation = "0123456789abcdef0123456789abcdef"
	setupProofTestHost = "master.example.test"
	setupProofTestFingerprint = "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func createTestSetupProof(t *testing.T, directory string, now time.Time) (SetupBootstrapProof, uint32, uint32) {
	t.Helper()
	uid, gid := uint32(os.Geteuid()), uint32(os.Getegid())
	proof, err := CreateSetupBootstrapProofAt(directory, uid, gid,
		setupProofTestOperation, setupProofTestHost, setupProofTestFingerprint, now)
	if err != nil {
		t.Fatal(err)
	}
	return proof, uid, gid
}

func TestSetupBootstrapProofIsRootOwnedScopedHashedAndSingleUse(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	proof, uid, gid := createTestSetupProof(t, directory, now)
	if proof.Status != "authorized" || !setupBootstrapTokenPattern.MatchString(proof.Token) ||
		proof.OperationID != setupProofTestOperation || proof.TargetHost != setupProofTestHost ||
		proof.HostKeyFingerprint != setupProofTestFingerprint || !proof.ExpiresAt.Equal(now.Add(setupBootstrapProofLifetime)) {
		t.Fatalf("unexpected Setup bootstrap proof: %+v", proof)
	}
	name := setupBootstrapProofName(setupProofTestOperation)
	data, err := os.ReadFile(filepath.Join(directory, name))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), proof.Token) || !strings.Contains(string(data), "token_sha256") {
		t.Fatal("runtime proof must contain only the token digest, never the bearer token")
	}
	var dirStat unix.Stat_t
	if err := unix.Lstat(directory, &dirStat); err != nil {
		t.Fatal(err)
	}
	if dirStat.Mode&unix.S_IFMT != unix.S_IFDIR || dirStat.Uid != uid || dirStat.Gid != gid || dirStat.Mode&07777 != 0710 {
		t.Fatalf("proof directory ownership/mode is not restricted: got uid=%d gid=%d mode=%#o; want uid=%d gid=%d mode=%#o", dirStat.Uid, dirStat.Gid, dirStat.Mode&07777, uid, gid, uint32(0710))
	}
	var fileStat unix.Stat_t
	if err := unix.Lstat(filepath.Join(directory, name), &fileStat); err != nil {
		t.Fatal(err)
	}
	if fileStat.Mode&unix.S_IFMT != unix.S_IFREG || fileStat.Uid != uid || fileStat.Gid != gid || fileStat.Mode&07777 != 0640 || fileStat.Nlink != 1 {
		t.Fatalf("proof file ownership/mode/link count is unsafe: %+v", fileStat)
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(time.Second)); err != nil {
		t.Fatalf("valid proof was rejected: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(directory, name)); !os.IsNotExist(err) {
		t.Fatalf("consumed proof still exists: %v", err)
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(2*time.Second)); err == nil {
		t.Fatal("consumed proof was replayed")
	}
}

func TestSetupBootstrapProofRejectsWrongTokenAndBindingsWithoutConsuming(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	proof, uid, gid := createTestSetupProof(t, directory, now)
	wrongToken := strings.Repeat("b", 64)
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, wrongToken,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now); err == nil {
		t.Fatal("wrong bearer token was accepted")
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, "other.example.test", proof.HostKeyFingerprint, now); err == nil {
		t.Fatal("proof was accepted for another target host")
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, "SHA256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now); err == nil {
		t.Fatal("proof was accepted for another SSH host-key fingerprint")
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now); err != nil {
		t.Fatalf("invalid attempts consumed the legitimate proof: %v", err)
	}
}

func TestSetupBootstrapProofRejectsExpiredMalformedAndReplacedFiles(t *testing.T) {
	t.Run("expired", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "proofs")
		now := time.Now().UTC()
		proof, uid, gid := createTestSetupProof(t, directory, now)
		if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
			proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(3*time.Minute)); err == nil {
			t.Fatal("expired proof was accepted")
		}
	})
	t.Run("invalid input", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "proofs")
		now := time.Now().UTC()
		uid, gid := uint32(os.Geteuid()), uint32(os.Getegid())
		if _, err := CreateSetupBootstrapProofAt(directory, uid, gid, "../escape",
			setupProofTestHost, setupProofTestFingerprint, now); err == nil {
			t.Fatal("path-like operation ID was accepted")
		}
		if _, err := CreateSetupBootstrapProofAt(directory, uid, gid, setupProofTestOperation,
			setupProofTestHost, "not-a-fingerprint", now); err == nil {
			t.Fatal("malformed SSH fingerprint was accepted")
		}
	})
	t.Run("symlink replacement", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "proofs")
		now := time.Now().UTC()
		proof, uid, gid := createTestSetupProof(t, directory, now)
		name := setupBootstrapProofName(proof.OperationID)
		if err := os.Remove(filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/etc/passwd", filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
		if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
			proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now); err == nil {
			t.Fatal("symlinked proof file was accepted")
		}
	})
	t.Run("no replacement", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "proofs")
		now := time.Now().UTC()
		_, uid, gid := createTestSetupProof(t, directory, now)
		if _, err := CreateSetupBootstrapProofAt(directory, uid, gid, setupProofTestOperation,
			setupProofTestHost, setupProofTestFingerprint, now); err == nil {
			t.Fatal("existing one-time proof was overwritten")
		}
	})
}

func TestSetupBootstrapProofCanBeReissuedAfterExpiry(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	first, uid, gid := createTestSetupProof(t, directory, now)
	retryAt := now.Add(setupBootstrapProofLifetime + time.Second)
	second, err := CreateSetupBootstrapProofAt(directory, uid, gid,
		first.OperationID, first.TargetHost, first.HostKeyFingerprint, retryAt)
	if err != nil {
		t.Fatalf("expired proof blocked a retry: %v", err)
	}
	if second.Token == first.Token || !second.ExpiresAt.Equal(retryAt.Add(setupBootstrapProofLifetime)) {
		t.Fatal("retry did not issue a fresh short-lived proof")
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, first.Token,
		first.OperationID, first.TargetHost, first.HostKeyFingerprint, retryAt); err == nil {
		t.Fatal("the superseded proof token remained valid")
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, second.Token,
		second.OperationID, second.TargetHost, second.HostKeyFingerprint, retryAt); err != nil {
		t.Fatalf("fresh proof could not be consumed: %v", err)
	}
}

func TestSetupBootstrapProofDoesNotRemoveExpiredProofForDifferentBinding(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	first, uid, gid := createTestSetupProof(t, directory, now)
	retryAt := now.Add(setupBootstrapProofLifetime + time.Second)
	if _, err := CreateSetupBootstrapProofAt(directory, uid, gid,
		first.OperationID, first.TargetHost, "SHA256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", retryAt); err == nil {
		t.Fatal("expired proof with a different SSH fingerprint was replaced")
	}
	if _, err := os.Lstat(filepath.Join(directory, setupBootstrapProofName(first.OperationID))); err != nil {
		t.Fatalf("mismatched retry removed the existing proof: %v", err)
	}
}

func TestSetupBootstrapProofConcurrentExpiryReplacementCannotDeleteNewProof(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	first, uid, gid := createTestSetupProof(t, directory, now)
	retryAt := now.Add(setupBootstrapProofLifetime + time.Second)
	start := make(chan struct{})
	var workers sync.WaitGroup
	var second SetupBootstrapProof
	var createErr, consumeErr error
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		second, createErr = CreateSetupBootstrapProofAt(directory, uid, gid,
			first.OperationID, first.TargetHost, first.HostKeyFingerprint, retryAt)
	}()
	go func() {
		defer workers.Done()
		<-start
		consumeErr = ConsumeSetupBootstrapProofAt(directory, uid, gid, first.Token,
			first.OperationID, first.TargetHost, first.HostKeyFingerprint, retryAt)
	}()
	close(start)
	workers.Wait()
	if createErr != nil {
		t.Fatalf("expired proof reissue failed during concurrent consume: %v", createErr)
	}
	if consumeErr == nil {
		t.Fatal("expired proof was unexpectedly consumed during retry")
	}
	if second.Token == "" || second.Token == first.Token {
		t.Fatal("expired proof retry did not return a fresh bearer token")
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, second.Token,
		second.OperationID, second.TargetHost, second.HostKeyFingerprint, retryAt); err != nil {
		t.Fatalf("concurrent stale consumer removed or invalidated the new proof: %v", err)
	}
}

func TestSetupBootstrapProofHasExactlyOneConcurrentConsumer(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	proof, uid, gid := createTestSetupProof(t, directory, now)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			errs <- ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
				proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(time.Second))
		}()
	}
	close(start)
	workers.Wait()
	close(errs)
	successes, failures := 0, 0
	for err := range errs {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("concurrent proof consumers: successes=%d failures=%d; want exactly one each", successes, failures)
	}
}

func TestSetupBootstrapProofRejectsHardLinkedFiles(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	proof, uid, gid := createTestSetupProof(t, directory, now)
	name := setupBootstrapProofName(proof.OperationID)
	original := filepath.Join(directory, name)
	linked := filepath.Join(directory, "linked-proof.json")
	if err := os.Link(original, linked); err != nil {
		t.Fatal(err)
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now); err == nil {
		t.Fatal("hard-linked proof file was accepted")
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("invalid proof attempt removed the original file: %v", err)
	}
}

func TestSetupBootstrapProofRejectsPermissionDrift(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	proof, uid, gid := createTestSetupProof(t, directory, now)
	name := setupBootstrapProofName(proof.OperationID)
	if err := os.Chmod(filepath.Join(directory, name), 0660); err != nil {
		t.Fatal(err)
	}
	if err := ConsumeSetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now); err == nil {
		t.Fatal("proof file with unsafe permissions was accepted")
	}
}

func TestSetupBootstrapProofVerificationIsReadOnlyAndRetryable(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	proof, uid, gid := createTestSetupProof(t, directory, now)
	name := setupBootstrapProofName(proof.OperationID)
	path := filepath.Join(directory, name)

	for attempt := 0; attempt < 2; attempt++ {
		if err := VerifySetupBootstrapProofAt(directory, uid, gid, proof.Token,
			proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(time.Second)); err != nil {
			t.Fatalf("valid proof verification attempt %d failed: %v", attempt+1, err)
		}
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("read-only proof verification removed the root-owned proof: %v", err)
		}
	}

	if err := VerifySetupBootstrapProofAt(directory, uid, gid, strings.Repeat("b", 64),
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(time.Second)); err == nil {
		t.Fatal("wrong token was accepted by read-only proof verification")
	}
	if err := VerifySetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, "other.example.test", proof.HostKeyFingerprint, now.Add(time.Second)); err == nil {
		t.Fatal("proof was accepted for a different target")
	}
	if err := VerifySetupBootstrapProofAt(directory, uid, gid, proof.Token,
		proof.OperationID, proof.TargetHost, proof.HostKeyFingerprint, now.Add(3*time.Minute)); err == nil {
		t.Fatal("expired proof was accepted")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("invalid verification attempt removed the root-owned proof: %v", err)
	}
}


// TestSetupBootstrapProofReissueRequiresTheExactBindingAndInvalidatesTheOldToken
// exercises the root-helper-only process-recovery path.
func TestSetupBootstrapProofReissueRequiresTheExactBindingAndInvalidatesTheOldToken(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "proofs")
	now := time.Now().UTC()
	first, uid, gid := createTestSetupProof(t, directory, now)

	if _, err := ReissueSetupBootstrapProofAt(directory, uid, gid,
		first.OperationID, "other.example.test", first.HostKeyFingerprint, now.Add(time.Second)); err == nil {
		t.Fatal("proof reauthorization for another target was accepted")
	}
	if _, err := ReissueSetupBootstrapProofAt(directory, uid, gid,
		first.OperationID, first.TargetHost, "SHA256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now.Add(time.Second)); err == nil {
		t.Fatal("proof reauthorization for another SSH fingerprint was accepted")
	}
	if err := VerifySetupBootstrapProofAt(directory, uid, gid, first.Token,
		first.OperationID, first.TargetHost, first.HostKeyFingerprint, now.Add(time.Second)); err != nil {
		t.Fatalf("mismatched reauthorization invalidated the original proof: %v", err)
	}

	second, err := ReissueSetupBootstrapProofAt(directory, uid, gid,
		first.OperationID, first.TargetHost, first.HostKeyFingerprint, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("same-binding proof reauthorization failed: %v", err)
	}
	if second.Token == first.Token || second.OperationID != first.OperationID ||
		second.TargetHost != first.TargetHost || second.HostKeyFingerprint != first.HostKeyFingerprint ||
		!second.ExpiresAt.Equal(now.Add(2*time.Second+setupBootstrapProofLifetime)) {
		t.Fatalf("reauthorized proof does not contain a fresh token and exact original binding: first=%+v second=%+v", first, second)
	}
	if err := VerifySetupBootstrapProofAt(directory, uid, gid, first.Token,
		first.OperationID, first.TargetHost, first.HostKeyFingerprint, now.Add(3*time.Second)); err == nil {
		t.Fatal("superseded bearer token remained valid after proof reauthorization")
	}
	if err := VerifySetupBootstrapProofAt(directory, uid, gid, second.Token,
		second.OperationID, second.TargetHost, second.HostKeyFingerprint, now.Add(3*time.Second)); err != nil {
		t.Fatalf("fresh reauthorized proof was not verifiable: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(directory, setupBootstrapProofName(second.OperationID)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), first.Token) || strings.Contains(string(data), second.Token) ||
		!strings.Contains(string(data), "token_sha256") {
		t.Fatal("root-helper proof file must contain only the fresh token digest, never bearer material")
	}
}
