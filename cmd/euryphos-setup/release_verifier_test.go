package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type releaseVerifierRoundTripper func(*http.Request) (*http.Response, error)

func (fn releaseVerifierRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

type fakeSetupGHRunner struct {
	repositoryID string
	sourceRef    string
	sourceCommit string
	verifyCalls  [][]string
	outputOverride []byte
	reject       bool
}

func (f *fakeSetupGHRunner) LookPath(name string) (string, error) {
	if name != "gh" {
		return "", fmt.Errorf("unexpected command lookup %q", name)
	}
	return "/test/bin/gh", nil
}

func (f *fakeSetupGHRunner) Run(_ context.Context, executable string, args ...string) ([]byte, error) {
	if executable != "/test/bin/gh" {
		return nil, fmt.Errorf("unexpected executable %q", executable)
	}
	switch {
	case len(args) == 1 && args[0] == "version":
		return []byte("gh version 2.63.1 (2026-11-30)\nhttps://github.com/cli/cli"), nil
	case len(args) == 3 && args[0] == "attestation" && args[1] == "verify" && args[2] == "--help":
		return []byte("--signer-workflow --source-ref --source-digest --deny-self-hosted-runners"), nil
	case len(args) >= 3 && args[0] == "attestation" && args[1] == "verify":
		if f.reject {
			return nil, fmt.Errorf("verification rejected")
		}
		f.verifyCalls = append(f.verifyCalls, append([]string(nil), args...))
		if f.outputOverride != nil {
			return append([]byte(nil), f.outputOverride...), nil
		}
		filename := args[2]
		data, err := osReadFile(filename)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		subjectName := filepath.Base(filename)
		output := makeGHAttestationOutput(
			subjectName, hex.EncodeToString(sum[:]), f.repositoryID, f.sourceRef, f.sourceCommit,
		)
		return output, nil
	default:
		return nil, fmt.Errorf("unexpected GitHub CLI arguments: %v", args)
	}
}

// Replaced in tests that need platform-independent command fixtures.
var osReadFile = func(name string) ([]byte, error) {
	return os.ReadFile(name)
}

func makeGHAttestationOutput(subjectName, subjectSHA, repositoryID, sourceRef, sourceCommit string) []byte {
	repositoryURL := "https://github.com/" + euryphosReleaseRepository
	san := euryphosReleaseSignerWorkflow + "@" + sourceRef
	result := []map[string]any{{
		"verificationResult": map[string]any{
			"statement": map[string]any{
				"subject": []map[string]any{{
					"name": subjectName,
					"digest": map[string]string{"sha256": subjectSHA},
				}},
				"predicateType": euryphosReleasePredicate,
				"predicate": map[string]any{
					"buildDefinition": map[string]any{
						"buildType": euryphosGitHubActionsBuildType,
						"externalParameters": map[string]any{
							"workflow": map[string]string{
								"ref": sourceRef,
								"repository": repositoryURL,
								"path": euryphosReleaseWorkflowPath,
							},
						},
						"internalParameters": map[string]any{
							"github": map[string]string{
								"runner_environment": "github-hosted",
								"repository_id": repositoryID,
							},
						},
						"resolvedDependencies": []map[string]any{{
							"uri": "git+" + repositoryURL + "@" + sourceRef,
							"digest": map[string]string{"gitCommit": sourceCommit},
						}},
					},
					"runDetails": map[string]any{
						"builder": map[string]string{
							"id": "https://" + euryphosReleaseSignerWorkflow + "@" + sourceRef,
						},
					},
				},
			},
			"signature": map[string]any{
				"certificate": map[string]string{
					"issuer": euryphosReleaseOIDCIssuer,
					"subjectAlternativeName": san,
					"sourceRepository": repositoryURL,
					"sourceRepositoryOwner": "gitarman94",
					"sourceRepositoryIdentifier": repositoryID,
				},
			},
			"verifiedTimestamps": []map[string]any{{"logIndex": 42}},
		},
	}}
	encoded, _ := json.Marshal(result)
	return encoded
}

func releaseVerifierFixture(t *testing.T, architecture string, checksumMatches bool) (*setupReleaseVerifier, *fakeSetupGHRunner, string, string) {
	t.Helper()
	versionTag := "v1.2.3"
	sourceRef := "refs/tags/" + versionTag
	sourceCommit := strings.Repeat("1", 40)
	repositoryID := "123456789"
	assetName := "euryphos-linux-" + architecture + ".tar.gz"
	archive := []byte("test Euryphos release archive " + architecture)
	archiveHash := sha256.Sum256(archive)
	archiveSHA := hex.EncodeToString(archiveHash[:])
	if !checksumMatches {
		archiveSHA = strings.Repeat("f", 64)
	}
	checksumFile := []byte(archiveSHA + "  " + assetName + "\n")

	apiBase := "https://api.github.com"
	assetURL := func(id int) string {
		return fmt.Sprintf("%s/repos/%s/releases/assets/%d", apiBase, euryphosReleaseRepository, id)
	}
	archiveURL, checksumsURL := assetURL(1), assetURL(2)
	releaseJSON := fmt.Sprintf(
		`{"tag_name":%q,"draft":false,"assets":[{"id":1,"name":%q,"size":%d,"url":%q},{"id":2,"name":%q,"size":%d,"url":%q}]}`,
		versionTag, assetName, len(archive), archiveURL, euryphosReleaseChecksums, len(checksumFile), checksumsURL,
	)
	transport := releaseVerifierRoundTripper(func(request *http.Request) (*http.Response, error) {
		var body []byte
		switch request.URL.Path {
		case "/repos/" + euryphosReleaseRepository:
			body = []byte(`{"id":123456789}`)
		case "/repos/" + euryphosReleaseRepository + "/releases/tags/" + versionTag:
			body = []byte(releaseJSON)
		case "/repos/" + euryphosReleaseRepository + "/git/ref/tags/" + versionTag:
			body = []byte(`{"object":{"sha":"` + sourceCommit + `","type":"commit"}}`)
		case "/repos/" + euryphosReleaseRepository + "/releases/assets/1":
			body = archive
		case "/repos/" + euryphosReleaseRepository + "/releases/assets/2":
			body = checksumFile
		default:
			return nil, fmt.Errorf("unexpected GitHub API request %s", request.URL.Path)
		}
		response := &http.Response{
			StatusCode: http.StatusOK,
			Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(string(body))),
			ContentLength: int64(len(body)),
			Request: request,
		}
		return response, nil
	})
	gh := &fakeSetupGHRunner{
		repositoryID: repositoryID,
		sourceRef: sourceRef,
		sourceCommit: sourceCommit,
	}
	verifier := &setupReleaseVerifier{
		client: &http.Client{Transport: transport},
		apiBase: apiBase,
		gh: gh,
		tempRoot: t.TempDir(),
		now: func() time.Time { return testTime().Add(3 * time.Minute) },
	}
	return verifier, gh, versionTag, archiveSHA
}

func TestSetupReleaseVerifierChecksBothAttestationSubjectsAndChecksum(t *testing.T) {
	verifier, gh, versionTag, archiveSHA := releaseVerifierFixture(t, "amd64", true)
	fixtureOutput := makeGHAttestationOutput("euryphos-linux-amd64.tar.gz", archiveSHA, gh.repositoryID, gh.sourceRef, gh.sourceCommit)
	var fixtureEntries []ghAttestationEntry
	if err := json.Unmarshal(fixtureOutput, &fixtureEntries); err != nil {
		t.Fatalf("decode attestation fixture: %v", err)
	}
	wantBuilderID := "https://" + euryphosReleaseSignerWorkflow + "@" + gh.sourceRef
	if got := fixtureEntries[0].VerificationResult.Statement.Predicate.RunDetails.Builder.ID; got != wantBuilderID {
		t.Fatalf("fixture builder ID = %q, want %q", got, wantBuilderID)
	}
	evidence, err := verifier.Verify(context.Background(), versionTag, "x86_64")
	if err != nil {
		t.Fatalf("verify signed release: %v", err)
	}
	if evidence.Repository != euryphosReleaseRepository ||
		evidence.RepositoryID != "123456789" ||
		evidence.VersionTag != versionTag ||
		evidence.SourceRef != "refs/tags/"+versionTag ||
		evidence.SourceCommit != strings.Repeat("1", 40) ||
		evidence.AssetName != "euryphos-linux-amd64.tar.gz" ||
		evidence.AssetSHA256 != archiveSHA ||
		evidence.ChecksumsDeclaredAssetSHA256 != archiveSHA ||
		evidence.Architecture != "amd64" ||
		evidence.CertificateSAN == "" ||
		evidence.VerifiedAt.IsZero() {
		t.Fatalf("release evidence does not contain the verified release identity: %+v", evidence)
	}
	if len(gh.verifyCalls) != 2 {
		t.Fatalf("attestation verifier was called %d times, want archive and SHA256SUMS", len(gh.verifyCalls))
	}
	for _, args := range gh.verifyCalls {
		joined := strings.Join(args, " ")
		for _, required := range []string{
			"--repo " + euryphosReleaseRepository,
			"--signer-workflow " + euryphosReleaseSignerWorkflow,
			"--predicate-type " + euryphosReleasePredicate,
			"--cert-oidc-issuer " + euryphosReleaseOIDCIssuer,
			"--source-ref refs/tags/" + versionTag,
			"--source-digest " + strings.Repeat("1", 40),
			"--deny-self-hosted-runners",
			"--format json",
		} {
			if !strings.Contains(joined, required) {
				t.Errorf("gh verification command is missing %q: %v", required, args)
			}
		}
	}
	if err := validateSetupReleaseVerificationEvidence(evidence, "x86_64"); err != nil {
		t.Fatalf("validate verified release evidence: %v", err)
	}
}

func TestSetupReleaseVerifierFailsBeforeAttestationOnChecksumMismatch(t *testing.T) {
	verifier, gh, versionTag, _ := releaseVerifierFixture(t, "amd64", false)
	if _, err := verifier.Verify(context.Background(), versionTag, "amd64"); err == nil {
		t.Fatal("release archive mismatching SHA256SUMS was accepted")
	}
	if len(gh.verifyCalls) != 0 {
		t.Fatal("attestation verification ran before the checksum manifest matched the downloaded archive")
	}
}

func TestSetupReleaseVerifierRejectsMissingGHAndWrongVersion(t *testing.T) {
	verifier, _, versionTag, _ := releaseVerifierFixture(t, "amd64", true)
	verifier.gh = &unavailableSetupGHRunner{}
	if _, err := verifier.Verify(context.Background(), versionTag, "amd64"); err == nil {
		t.Fatal("release verification succeeded without GitHub CLI")
	}
	if _, err := verifier.Verify(context.Background(), "latest", "amd64"); err == nil {
		t.Fatal("non-version release selector was accepted")
	}
}

type unavailableSetupGHRunner struct{}

func (*unavailableSetupGHRunner) LookPath(string) (string, error) {
	return "", fmt.Errorf("not installed")
}
func (*unavailableSetupGHRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, fmt.Errorf("not installed")
}

func TestReleaseChecksumManifestRequiresOneExactEntry(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "SHA256SUMS")
		sum := strings.Repeat("a", 64)
		if err := os.WriteFile(path, []byte(sum+"  euryphos-linux-arm64.tar.gz\n"), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := parseReleaseChecksumManifest(path, "euryphos-linux-arm64.tar.gz")
		if err != nil || got != sum {
			t.Fatalf("parse checksum = %q, %v; want %q, nil", got, err, sum)
		}
	})
	t.Run("duplicate selected archive", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "SHA256SUMS")
		sum := strings.Repeat("a", 64)
		data := sum+"  euryphos-linux-amd64.tar.gz\n"+sum+" *euryphos-linux-amd64.tar.gz\n"
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := parseReleaseChecksumManifest(path, "euryphos-linux-amd64.tar.gz"); err == nil {
			t.Fatal("duplicate checksum entry was accepted")
		}
	})
}

func TestReleaseVerifierVersionFloor(t *testing.T) {
	for _, test := range []struct {
		version string
		want bool
	}{
		{"2.63.0", true},
		{"2.63.1", true},
		{"2.70.0", true},
		{"2.62.9", false},
		{"2.6", false},
		{"dev", false},
	} {
		if got := versionAtLeast(test.version, setupReleaseMinimumGHVersion); got != test.want {
			t.Errorf("versionAtLeast(%q) = %v, want %v", test.version, got, test.want)
		}
	}
}

func TestReleaseVerifierAttestationRejectsWrongSubjectDigestAndWorkflow(t *testing.T) {
	v, gh, versionTag, _ := releaseVerifierFixture(t, "amd64", true)
	output := makeGHAttestationOutput(
		"euryphos-linux-amd64.tar.gz", strings.Repeat("0", 64),
		gh.repositoryID, gh.sourceRef, gh.sourceCommit,
	)
	gh.outputOverride = output
	ctx := context.Background()
	ghPath := "/test/bin/gh"
	// Directly exercise the parser via the fake command runner.
	if _, err := v.verifyAttestation(
		ctx, ghPath, filepath.Join(t.TempDir(), "release.tar.gz"),
		"euryphos-linux-amd64.tar.gz", strings.Repeat("1", 64),
		versionTag, "refs/tags/"+versionTag, gh.sourceCommit, 123456789,
	); err == nil {
		t.Fatal("attestation for a different subject digest was accepted")
	}
}


func TestSetupReleaseVerifierRetainsOnlyVerifiedPrivateArchiveUntilClosed(t *testing.T) {
	verifier, _, versionTag, expectedSHA := releaseVerifierFixture(t, "amd64", true)
	artifact, err := verifier.VerifyRetained(context.Background(), versionTag, "amd64")
	if err != nil {
		t.Fatalf("verify and retain signed release: %v", err)
	}
	defer artifact.Close()
	if artifact.Evidence.AssetSHA256 != expectedSHA || artifact.Evidence.VersionTag != versionTag {
		t.Fatalf("retained artifact evidence mismatch: %+v", artifact.Evidence)
	}
	info, err := os.Stat(artifact.ArchivePath)
	if err != nil {
		t.Fatalf("stat retained archive: %v", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("retained archive mode = %v, want regular 0600", info.Mode())
	}
	data, err := os.ReadFile(artifact.ArchivePath)
	if err != nil {
		t.Fatalf("read retained archive: %v", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expectedSHA {
		t.Fatal("retained archive bytes do not match the attested SHA-256")
	}
	path := artifact.ArchivePath
	if err := artifact.Close(); err != nil {
		t.Fatalf("close retained artifact: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("retained archive still exists after Close: %v", err)
	}
}
