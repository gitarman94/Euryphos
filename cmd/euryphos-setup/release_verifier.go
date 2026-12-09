package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	setupReleaseMaxArchiveBytes     = int64(512 << 20)
	setupReleaseMaxChecksumsBytes   = int64(1 << 20)
	setupReleaseMaxAPIResponseBytes = int64(2 << 20)
	setupReleaseMaxVerifierOutputBytes = 8 << 20
	setupReleaseVerifierTimeout     = 3 * time.Minute
	setupReleaseMinimumGHVersion    = "2.63.0"
	euryphosGitHubActionsBuildType  = "https://actions.github.io/buildtypes/workflow/v1"
)

var setupReleaseGHVersionPattern = regexp.MustCompile("^([0-9]+)\\.([0-9]+)\\.([0-9]+)$")

type setupGHCommandRunner interface {
	LookPath(string) (string, error)
	Run(context.Context, string, ...string) ([]byte, error)
}

type execSetupGHCommandRunner struct{}

// LookPath locates the configured release verification executable.
func (execSetupGHCommandRunner) LookPath(name string) (string, error) {
	return exec.LookPath(name)
}

// Run runs a bounded release verification command.
func (execSetupGHCommandRunner) Run(ctx context.Context, executable string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, executable, args...)
	stdout := &boundedCommandBuffer{limit: setupReleaseMaxVerifierOutputBytes}
	stderr := &boundedCommandBuffer{limit: 64 << 10}
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("GitHub CLI command failed: %w", err)
	}
	return append([]byte(nil), stdout.Bytes()...), nil
}

type boundedCommandBuffer struct {
	data  []byte
	limit int
}

// Write captures verifier output while enforcing the configured size limit.
func (b *boundedCommandBuffer) Write(p []byte) (int, error) {
	if len(b.data)+len(p) > b.limit {
		return 0, errors.New("command output exceeds the configured limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

// Bytes returns the captured verifier output.
func (b *boundedCommandBuffer) Bytes() []byte { return b.data }

type setupReleaseVerifier struct {
	client   *http.Client
	apiBase  string
	gh       setupGHCommandRunner
	tempRoot string
	now      func() time.Time
}

// newSetupReleaseVerifier creates the release verifier using the approved trust configuration.
func newSetupReleaseVerifier() *setupReleaseVerifier {
	client := &http.Client{
		Timeout: setupReleaseVerifierTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("GitHub release download redirected too many times")
			}
			if req.URL.Scheme != "https" || req.URL.User != nil || !allowedGitHubReleaseHost(req.URL.Hostname()) {
				return errors.New("GitHub release download redirected outside the trusted HTTPS hosts")
			}
			return nil
		},
	}
	return &setupReleaseVerifier{
		client: client,
		apiBase: "https://api.github.com",
		gh: execSetupGHCommandRunner{},
		now: func() time.Time { return time.Now().UTC() },
	}
}

// allowedGitHubReleaseHost checks whether a release asset URL uses an approved GitHub host.
func allowedGitHubReleaseHost(host string) bool {
	host = strings.ToLower(host)
	return host == "api.github.com" || host == "github.com" ||
		host == "release-assets.githubusercontent.com" ||
		host == "objects.githubusercontent.com"
}

type githubReleaseResponse struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Assets  []struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Size        int64  `json:"size"`
		URL         string `json:"url"`
		ContentType string `json:"content_type"`
	} `json:"assets"`
}

type githubRepositoryResponse struct {
	ID int64 `json:"id"`
}

type githubGitRefResponse struct {
	Object struct {
		SHA  string `json:"sha"`
		Type string `json:"type"`
	} `json:"object"`
}

type githubGitTagResponse struct {
	Object struct {
		SHA  string `json:"sha"`
		Type string `json:"type"`
	} `json:"object"`
}

type ghAttestationEntry struct {
	VerificationResult struct {
		Statement struct {
			Subject []struct {
				Name   string            `json:"name"`
				Digest map[string]string `json:"digest"`
			} `json:"subject"`
			PredicateType string `json:"predicateType"`
			Predicate     struct {
				BuildDefinition struct {
					BuildType string `json:"buildType"`
					ExternalParameters struct {
						Workflow struct {
							Ref        string `json:"ref"`
							Repository string `json:"repository"`
							Path       string `json:"path"`
						} `json:"workflow"`
					} `json:"externalParameters"`
					InternalParameters struct {
						GitHub struct {
							RunnerEnvironment string `json:"runner_environment"`
							RepositoryID      string `json:"repository_id"`
						} `json:"github"`
					} `json:"internalParameters"`
					ResolvedDependencies []struct {
						URI    string            `json:"uri"`
						Digest map[string]string `json:"digest"`
					} `json:"resolvedDependencies"`
				} `json:"buildDefinition"`
				RunDetails struct {
					Builder struct {
						ID string `json:"id"`
					} `json:"builder"`
				} `json:"runDetails"`
			} `json:"predicate"`
		} `json:"statement"`
		Signature struct {
			Certificate struct {
				Issuer                     string          `json:"issuer"`
				SubjectAlternativeName     string          `json:"subjectAlternativeName"`
				SourceRepository           string          `json:"sourceRepository"`
				SourceRepositoryOwner      string          `json:"sourceRepositoryOwner"`
				SourceRepositoryIdentifier json.RawMessage `json:"sourceRepositoryIdentifier"`
			} `json:"certificate"`
		} `json:"signature"`
		VerifiedTimestamps []json.RawMessage `json:"verifiedTimestamps"`
	} `json:"verificationResult"`
}

type setupVerifiedAttestation struct {
	ReportSHA256 string
	CertificateSAN string
}

type setupVerifiedReleaseArtifact struct {
	Evidence   setupReleaseVerificationEvidence
	ArchivePath string
	SizeBytes int64
	cleanup    func()
}

// Close releases resources held by the release verifier.
func (a *setupVerifiedReleaseArtifact) Close() error {
	if a == nil || a.cleanup == nil {
		return nil
	}
	cleanup := a.cleanup
	a.cleanup = nil
	cleanup()
	return nil
}

// Verify verifies a release manifest, its assets and required attestations.
func (v *setupReleaseVerifier) Verify(ctx context.Context, versionTag, targetArchitecture string) (setupReleaseVerificationEvidence, error) {
	artifact, err := v.VerifyRetained(ctx, versionTag, targetArchitecture)
	if err != nil {
		return setupReleaseVerificationEvidence{}, err
	}
	defer artifact.Close()
	return artifact.Evidence, nil
}

// VerifyRetained revalidates release evidence retained by an existing Setup operation.
func (v *setupReleaseVerifier) VerifyRetained(ctx context.Context, versionTag, targetArchitecture string) (setupVerifiedReleaseArtifact, error) {
	if v == nil || v.client == nil || v.gh == nil {
		return setupVerifiedReleaseArtifact{}, errors.New("the workstation release verifier is not configured")
	}
	if !existingOperationVersionTagPattern.MatchString(versionTag) {
		return setupVerifiedReleaseArtifact{}, errors.New("enter an exact semantic version tag such as v1.2.3")
	}
	assetArchitecture, ok := releaseAssetArchitecture(targetArchitecture)
	if !ok {
		return setupVerifiedReleaseArtifact{}, errors.New("the connected Debian target architecture is unsupported for signed releases")
	}
	assetName := "euryphos-linux-" + assetArchitecture + ".tar.gz"

	ghPath, err := v.gh.LookPath("gh")
	if err != nil {
		return setupVerifiedReleaseArtifact{}, errors.New("GitHub CLI (gh) is required on this workstation to verify signed release provenance")
	}
	if err := v.checkGitHubCLI(ctx, ghPath); err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}

	repositoryID, err := v.fetchRepositoryID(ctx)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}
	release, err := v.fetchRelease(ctx, versionTag)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}
	sourceCommit, err := v.resolveTagCommit(ctx, versionTag)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}

	asset, err := uniqueReleaseAsset(release, assetName)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}
	checksums, err := uniqueReleaseAsset(release, euryphosReleaseChecksums)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}
	if asset.Size <= 0 || asset.Size > setupReleaseMaxArchiveBytes ||
		checksums.Size <= 0 || checksums.Size > setupReleaseMaxChecksumsBytes {
		return setupVerifiedReleaseArtifact{}, errors.New("the release asset size is outside the supported verification limits")
	}

	tempDir, err := os.MkdirTemp(v.tempRoot, "euryphos-release-verify-")
	if err != nil {
		return setupVerifiedReleaseArtifact{}, fmt.Errorf("create private release verification directory: %w", err)
	}
	keepTempDir := false
	defer func() {
		if !keepTempDir {
			_ = os.RemoveAll(tempDir)
		}
	}()
	if err := os.Chmod(tempDir, 0700); err != nil {
		return setupVerifiedReleaseArtifact{}, fmt.Errorf("protect release verification directory: %w", err)
	}

	archivePath := filepath.Join(tempDir, assetName)
	checksumsPath := filepath.Join(tempDir, euryphosReleaseChecksums)
	archiveSHA, err := v.downloadReleaseAsset(ctx, asset, archivePath, setupReleaseMaxArchiveBytes)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, fmt.Errorf("download selected release archive: %w", err)
	}
	checksumsSHA, err := v.downloadReleaseAsset(ctx, checksums, checksumsPath, setupReleaseMaxChecksumsBytes)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, fmt.Errorf("download release checksum manifest: %w", err)
	}
	declaredArchiveSHA, err := parseReleaseChecksumManifest(checksumsPath, assetName)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, err
	}
	if declaredArchiveSHA != archiveSHA {
		return setupVerifiedReleaseArtifact{}, errors.New("the downloaded archive does not match its SHA-256 entry in SHA256SUMS")
	}

	sourceRef := "refs/tags/" + versionTag
	archiveAttestation, err := v.verifyAttestation(ctx, ghPath, archivePath, assetName, archiveSHA, versionTag, sourceRef, sourceCommit, repositoryID)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, fmt.Errorf("release archive provenance verification failed: %w", err)
	}
	checksumsAttestation, err := v.verifyAttestation(ctx, ghPath, checksumsPath, euryphosReleaseChecksums, checksumsSHA, versionTag, sourceRef, sourceCommit, repositoryID)
	if err != nil {
		return setupVerifiedReleaseArtifact{}, fmt.Errorf("SHA256SUMS provenance verification failed: %w", err)
	}
	if archiveAttestation.CertificateSAN != checksumsAttestation.CertificateSAN {
		return setupVerifiedReleaseArtifact{}, errors.New("the release archive and SHA256SUMS were not signed by the same exact workflow identity")
	}

	now := time.Now().UTC()
	if v.now != nil {
		now = v.now().UTC()
	}
	evidence := setupReleaseVerificationEvidence{
		Repository: euryphosReleaseRepository,
		RepositoryID: strconv.FormatInt(repositoryID, 10),
		VersionTag: versionTag,
		SourceRef: sourceRef,
		SourceCommit: sourceCommit,
		Architecture: assetArchitecture,
		AssetName: assetName,
		AssetSizeBytes: asset.Size,
		AssetSHA256: archiveSHA,
		AssetAttestationReportSHA256: archiveAttestation.ReportSHA256,
		ChecksumsName: euryphosReleaseChecksums,
		ChecksumsSHA256: checksumsSHA,
		ChecksumsDeclaredAssetSHA256: declaredArchiveSHA,
		ChecksumsAttestationReportSHA256: checksumsAttestation.ReportSHA256,
		WorkflowPath: euryphosReleaseWorkflowPath,
		SignerWorkflow: euryphosReleaseSignerWorkflow,
		PredicateType: euryphosReleasePredicate,
		OIDCIssuer: euryphosReleaseOIDCIssuer,
		RunnerEnvironment: "github-hosted",
		CertificateSAN: archiveAttestation.CertificateSAN,
		VerifiedAt: now,
	}
	keepTempDir = true
	return setupVerifiedReleaseArtifact{
		Evidence: evidence,
		ArchivePath: archivePath,
		SizeBytes: asset.Size,
		cleanup: func() { _ = os.RemoveAll(tempDir) },
	}, nil
}

// checkGitHubCLI checks that the GitHub CLI is available and supported.
func (v *setupReleaseVerifier) checkGitHubCLI(ctx context.Context, ghPath string) error {
	versionOutput, err := v.gh.Run(ctx, ghPath, "version")
	if err != nil {
		return errors.New("could not determine the installed GitHub CLI version")
	}
	fields := strings.Fields(strings.SplitN(string(versionOutput), "\n", 2)[0])
	if len(fields) < 3 || fields[0] != "gh" || !versionAtLeast(fields[2], setupReleaseMinimumGHVersion) {
		return fmt.Errorf("GitHub CLI %s or newer is required for strict attestation verification", setupReleaseMinimumGHVersion)
	}
	helpOutput, err := v.gh.Run(ctx, ghPath, "attestation", "verify", "--help")
	if err != nil || !strings.Contains(string(helpOutput), "--signer-workflow") ||
		!strings.Contains(string(helpOutput), "--source-ref") ||
		!strings.Contains(string(helpOutput), "--source-digest") ||
		!strings.Contains(string(helpOutput), "--deny-self-hosted-runners") {
		return errors.New("the installed GitHub CLI lacks required strict release-attestation verification flags")
	}
	return nil
}

// versionAtLeast compares two dotted version strings.
func versionAtLeast(current, minimum string) bool {
	parse := func(value string) ([3]int, bool) {
		var parts [3]int
		matches := setupReleaseGHVersionPattern.FindStringSubmatch(strings.TrimPrefix(value, "v"))
		if matches == nil {
			return parts, false
		}
		for i := 0; i < 3; i++ {
			number, err := strconv.Atoi(matches[i+1])
			if err != nil {
				return parts, false
			}
			parts[i] = number
		}
		return parts, true
	}
	got, ok := parse(current)
	if !ok {
		return false
	}
	want, ok := parse(minimum)
	if !ok {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return got[i] > want[i]
		}
	}
	return true
}

// fetchRepositoryID fetches the stable identifier for a GitHub repository.
func (v *setupReleaseVerifier) fetchRepositoryID(ctx context.Context) (int64, error) {
	var repository githubRepositoryResponse
	if err := v.getJSON(ctx, "/repos/"+euryphosReleaseRepository, &repository); err != nil {
		return 0, fmt.Errorf("read canonical Euryphos repository identity: %w", err)
	}
	if repository.ID <= 0 {
		return 0, errors.New("GitHub returned an invalid Euryphos repository identity")
	}
	return repository.ID, nil
}

// fetchRelease fetches a GitHub release by tag.
func (v *setupReleaseVerifier) fetchRelease(ctx context.Context, versionTag string) (githubReleaseResponse, error) {
	var release githubReleaseResponse
	endpoint := "/repos/" + euryphosReleaseRepository + "/releases/tags/" + url.PathEscape(versionTag)
	if err := v.getJSON(ctx, endpoint, &release); err != nil {
		return githubReleaseResponse{}, fmt.Errorf("read Euryphos release %s: %w", versionTag, err)
	}
	if release.TagName != versionTag || release.Draft {
		return githubReleaseResponse{}, errors.New("the requested Euryphos release tag is missing, mismatched or still a draft")
	}
	return release, nil
}

// uniqueReleaseAsset returns one release asset matching the requested name.
func uniqueReleaseAsset(release githubReleaseResponse, name string) (githubReleaseResponseAsset, error) {
	var found *githubReleaseResponseAsset
	for _, item := range release.Assets {
		if item.Name != name {
			continue
		}
		if found != nil {
			return githubReleaseResponseAsset{}, fmt.Errorf("the GitHub release contains duplicate assets named %s", name)
		}
		candidate := githubReleaseResponseAsset{ID: item.ID, Name: item.Name, Size: item.Size, URL: item.URL}
		found = &candidate
	}
	if found == nil || found.ID <= 0 || found.Name == "" || found.URL == "" {
		return githubReleaseResponseAsset{}, fmt.Errorf("the GitHub release is missing the required %s asset", name)
	}
	return *found, nil
}

type githubReleaseResponseAsset struct {
	ID   int64
	Name string
	Size int64
	URL  string
}

// resolveTagCommit resolves a release tag to its commit.
func (v *setupReleaseVerifier) resolveTagCommit(ctx context.Context, versionTag string) (string, error) {
	var ref githubGitRefResponse
	if err := v.getJSON(ctx, "/repos/"+euryphosReleaseRepository+"/git/ref/tags/"+url.PathEscape(versionTag), &ref); err != nil {
		return "", fmt.Errorf("resolve the exact Git tag: %w", err)
	}
	objectSHA, objectType := ref.Object.SHA, ref.Object.Type
	for depth := 0; depth < 4; depth++ {
		if objectType == "commit" {
			if !setupCommitPattern.MatchString(objectSHA) {
				return "", errors.New("the release tag resolved to an invalid source commit")
			}
			return strings.ToLower(objectSHA), nil
		}
		if objectType != "tag" || !setupCommitPattern.MatchString(objectSHA) {
			return "", errors.New("the release tag reference has an unsupported or invalid Git object")
		}
		var tag githubGitTagResponse
		if err := v.getJSON(ctx, "/repos/"+euryphosReleaseRepository+"/git/tags/"+objectSHA, &tag); err != nil {
			return "", fmt.Errorf("dereference the annotated Git tag: %w", err)
		}
		objectSHA, objectType = tag.Object.SHA, tag.Object.Type
	}
	return "", errors.New("the release tag has too many annotated-tag indirections")
}

// getJSON fetches and decodes a bounded JSON response.
func (v *setupReleaseVerifier) getJSON(ctx context.Context, endpoint string, target any) error {
	base := strings.TrimRight(v.apiBase, "/")
	parsedBase, err := url.Parse(base)
	if err != nil || parsedBase.Scheme != "https" || parsedBase.Hostname() != "api.github.com" {
		return errors.New("release API base must be the official GitHub HTTPS API")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "Euryphos-Setup-ReleaseVerifier")
	response, err := v.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, setupReleaseMaxAPIResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read GitHub API response: %w", err)
	}
	if len(data) == 0 || int64(len(data)) > setupReleaseMaxAPIResponseBytes {
		return errors.New("GitHub API response is empty or exceeds the supported size")
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode GitHub API response: %w", err)
	}
	return nil
}

// downloadReleaseAsset downloads a release asset with size and host validation.
func (v *setupReleaseVerifier) downloadReleaseAsset(ctx context.Context, asset githubReleaseResponseAsset, destination string, maximum int64) (string, error) {
	parsed, err := url.Parse(asset.URL)
	expectedAssetPath := fmt.Sprintf("/repos/%s/releases/assets/%d", euryphosReleaseRepository, asset.ID)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "api.github.com" ||
		parsed.User != nil || parsed.Path != expectedAssetPath || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("the release asset URL is outside the official Euryphos GitHub release API")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/octet-stream")
	request.Header.Set("User-Agent", "Euryphos-Setup-ReleaseVerifier")
	response, err := v.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub release asset download returned HTTP %d", response.StatusCode)
	}
	if response.Request == nil || response.Request.URL.Scheme != "https" ||
		!allowedGitHubReleaseHost(response.Request.URL.Hostname()) {
		return "", errors.New("GitHub release asset response did not originate from an allowed HTTPS host")
	}
	if response.ContentLength >= 0 && response.ContentLength != asset.Size {
		return "", errors.New("GitHub release asset size differs from its release metadata")
	}
	if asset.Size > maximum {
		return "", errors.New("GitHub release asset exceeds the size limit")
	}

	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("create private release asset file: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, maximum+1))
	if err != nil {
		return "", fmt.Errorf("stream GitHub release asset: %w", err)
	}
	if written <= 0 || written > maximum || written != asset.Size {
		return "", errors.New("downloaded release asset is empty, oversized or differs from the published size")
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("sync downloaded release asset: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// parseReleaseChecksumManifest parses and validates a release checksum manifest.
func parseReleaseChecksumManifest(pathname, assetName string) (string, error) {
	data, err := os.ReadFile(pathname)
	if err != nil {
		return "", fmt.Errorf("read downloaded SHA256SUMS: %w", err)
	}
	if len(data) == 0 || len(data) > int(setupReleaseMaxChecksumsBytes) {
		return "", errors.New("SHA256SUMS is empty or exceeds the supported size")
	}
	found := ""
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 {
			return "", errors.New("SHA256SUMS contains an invalid checksum line")
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name != assetName {
			continue
		}
		if found != "" || !setupPlanDigestPattern.MatchString(fields[0]) {
			return "", errors.New("SHA256SUMS contains a duplicate or invalid checksum for the selected archive")
		}
		found = strings.ToLower(fields[0])
	}
	if found == "" {
		return "", fmt.Errorf("SHA256SUMS does not contain the selected %s archive", assetName)
	}
	return found, nil
}

// verifyAttestation verifies the release attestation against the approved repository.
func (v *setupReleaseVerifier) verifyAttestation(
	ctx context.Context,
	ghPath, filename, subjectName, subjectSHA256, versionTag, sourceRef, sourceCommit string,
	repositoryID int64,
) (setupVerifiedAttestation, error) {
	commandContext, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{
		"attestation", "verify", filename,
		"--repo", euryphosReleaseRepository,
		"--signer-workflow", euryphosReleaseSignerWorkflow,
		"--predicate-type", euryphosReleasePredicate,
		"--cert-oidc-issuer", euryphosReleaseOIDCIssuer,
		"--source-ref", sourceRef,
		"--source-digest", sourceCommit,
		"--deny-self-hosted-runners",
		"--format", "json",
	}
	output, err := v.gh.Run(commandContext, ghPath, args...)
	if err != nil {
		return setupVerifiedAttestation{}, errors.New("GitHub CLI rejected the artifact's provenance or could not retrieve its attestation")
	}
	var entries []ghAttestationEntry
	if err := json.Unmarshal(output, &entries); err != nil || len(entries) == 0 {
		return setupVerifiedAttestation{}, errors.New("GitHub CLI returned no parseable verified attestation results")
	}
	expectedRepositoryURL := "https://github.com/" + euryphosReleaseRepository
	expectedSAN := euryphosReleaseSignerWorkflow + "@" + sourceRef
	matched := false
	actualSAN := ""
	for _, entry := range entries {
		result := entry.VerificationResult
		certificate := result.Signature.Certificate
		if result.Statement.PredicateType != euryphosReleasePredicate ||
			certificate.Issuer != euryphosReleaseOIDCIssuer ||
			certificate.SourceRepositoryOwner != strings.SplitN(euryphosReleaseRepository, "/", 2)[0] ||
			(certificate.SourceRepository != euryphosReleaseRepository && certificate.SourceRepository != expectedRepositoryURL) ||
			rawJSONScalar(certificate.SourceRepositoryIdentifier) != strconv.FormatInt(repositoryID, 10) ||
			certificate.SubjectAlternativeName == "" ||
			!strings.Contains(certificate.SubjectAlternativeName, euryphosReleaseSignerWorkflow) ||
			!strings.Contains(certificate.SubjectAlternativeName, "@"+sourceRef) ||
			len(result.VerifiedTimestamps) == 0 {
			return setupVerifiedAttestation{}, errors.New("verified attestation certificate does not match the trusted repository, signer, issuer or tag identity")
		}
		if actualSAN != "" && actualSAN != certificate.SubjectAlternativeName {
			return setupVerifiedAttestation{}, errors.New("the verifier returned inconsistent certificate identities")
		}
		actualSAN = certificate.SubjectAlternativeName
		expectedBuilderID := "https://" + euryphosReleaseSignerWorkflow + "@" + sourceRef
		if result.Statement.Predicate.RunDetails.Builder.ID != expectedBuilderID {
			return setupVerifiedAttestation{}, errors.New("SLSA provenance builder ID does not identify the selected Euryphos release workflow and tag")
		}
		buildDefinition := result.Statement.Predicate.BuildDefinition
		workflow := buildDefinition.ExternalParameters.Workflow
		if buildDefinition.BuildType != euryphosGitHubActionsBuildType {
			return setupVerifiedAttestation{}, errors.New("SLSA provenance build type is not the expected GitHub Actions workflow build type")
		}
		if workflow.Ref != sourceRef || workflow.Path != euryphosReleaseWorkflowPath ||
			workflow.Repository != expectedRepositoryURL {
			return setupVerifiedAttestation{}, errors.New("SLSA provenance workflow source ref, repository or path does not match the selected release")
		}
		githubParameters := result.Statement.Predicate.BuildDefinition.InternalParameters.GitHub
		if githubParameters.RunnerEnvironment != "github-hosted" ||
			githubParameters.RepositoryID != strconv.FormatInt(repositoryID, 10) {
			return setupVerifiedAttestation{}, errors.New("SLSA provenance does not identify the expected GitHub-hosted runner and repository")
		}
		sourceMatched := false
		for _, dependency := range result.Statement.Predicate.BuildDefinition.ResolvedDependencies {
			if strings.Contains(dependency.URI, euryphosReleaseRepository) &&
				strings.HasSuffix(dependency.URI, "@"+sourceRef) &&
				strings.EqualFold(dependency.Digest["gitCommit"], sourceCommit) {
				sourceMatched = true
				break
			}
		}
		if !sourceMatched {
			return setupVerifiedAttestation{}, errors.New("SLSA provenance does not bind the selected tag to its resolved source commit")
		}
		entryMatched := false
		for _, subject := range result.Statement.Subject {
			if filepath.Base(subject.Name) == subjectName &&
				strings.EqualFold(subject.Digest["sha256"], subjectSHA256) {
				entryMatched = true
				break
			}
		}
		if !entryMatched {
			return setupVerifiedAttestation{}, errors.New("verified provenance statement does not contain the downloaded artifact's exact filename and SHA-256")
		}
		matched = true
	}
	if !matched {
		return setupVerifiedAttestation{}, errors.New("no verified attestation subject matched the selected release asset")
	}
	if !strings.Contains(actualSAN, expectedSAN) {
		return setupVerifiedAttestation{}, errors.New("the verified certificate subject does not bind the exact release workflow and tag")
	}
	reportHash := sha256.Sum256(output)
	return setupVerifiedAttestation{
		ReportSHA256: hex.EncodeToString(reportHash[:]),
		CertificateSAN: actualSAN,
	}, nil
}

// rawJSONScalar returns a normalized scalar value from JSON.
func rawJSONScalar(data json.RawMessage) string {
	if len(data) == 0 {
		return ""
	}
	var textValue string
	if json.Unmarshal(data, &textValue) == nil {
		return textValue
	}
	return strings.Trim(string(data), "\"")
}
