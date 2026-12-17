package main

import ("testing"; "strings")

func TestSetupMaintenanceHandoffCodeValidation(t *testing.T) {
	valid := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if !setupMaintenanceHandoffCodePattern.MatchString(valid) {
		t.Fatal("a 32-byte lowercase hexadecimal handoff code should be valid")
	}
	for _, invalid := range []string{"", "short", valid[:63], valid + "0", "G" + valid[1:], "../../" + valid, " " + valid} {
		if setupMaintenanceHandoffCodePattern.MatchString(invalid) {
			t.Errorf("invalid handoff code accepted: %q", invalid)
		}
	}
}

func TestRemoteMasterHTTPSCommandPinsTrustAndForbidsHTTP(t *testing.T) {
	command := remoteMasterHTTPSCommand(`curl --cacert "$trust_bundle" --connect-to "$connect_to" "https://$url_host:$https_port/api/health"`)
	for _, required := range []string{"EURYPHOS_HTTPS_SERVER_NAME","EURYPHOS_HTTPS_LISTEN","export-master-certificate","--cacert","export trust_bundle https_port url_host connect_to","https://$url_host:$https_port/api/health"} {
		if !strings.Contains(command, required) { t.Errorf("remote HTTPS command missing %q", required) }
	}
	for _, forbidden := range []string{"http://","--insecure","--ssl-no-revoke","127.0.0.1:80","trust-roots.pem"} {
		if strings.Contains(command, forbidden) { t.Errorf("remote HTTPS command contains forbidden value %q", forbidden) }
	}
}

func TestRemoteMasterHTTPSBearerPayloadFramesCredentialAndBody(t *testing.T) {
	token := strings.Repeat("a", 64)
	body := []byte(`{"event_id":"event-test","outcome":"accepted"}`)
	got, err := remoteMasterHTTPSBearerPayload(token, body)
	if err != nil {
		t.Fatalf("valid bearer rejected: %v", err)
	}
	want := token + "\n" + string(body)
	if string(got) != want {
		t.Fatalf("framed request=%q want=%q", got, want)
	}

	for _, invalid := range []string{"", "short", strings.Repeat("A", 64), token + "\n", token[:63]} {
		if _, err := remoteMasterHTTPSBearerPayload(invalid, body); err == nil {
			t.Errorf("invalid bearer %q accepted", invalid)
		}
	}
}

func TestRemoteMasterHTTPSBearerCommandKeepsCredentialOutOfArguments(t *testing.T) {
	command := remoteMasterHTTPSCommandWithBearer(`curl --config "$authorization_file" --data-binary @- "https://$url_host:$https_port/api/v1/setup/pki-audit/receipt"`)
	for _, required := range []string{
		"[ -d /dev/shm ] && [ ! -L /dev/shm ]",
		"authorization_fs=\"$(stat -f -c %T /dev/shm 2>/dev/null)\"",
		"[ \"$authorization_fs\" = \"tmpfs\" ]",
		"authorization_owner=\"$(stat -c %u /dev/shm 2>/dev/null)\"",
		"[ \"$authorization_owner\" = \"0\" ]",
		"authorization_mode=\"$(stat -c %a /dev/shm 2>/dev/null)\"",
		"case \"$authorization_mode\" in",
		"authorization_mode_value=$((0$authorization_mode))",
		"authorization_mode_value & 0022",
		"authorization_mode_value & 01000",
		"if [ $((authorization_mode_value & 0022)) -ne 0 ] && [ $((authorization_mode_value & 01000)) -eq 0 ]; then",
		"*[!0-7]*) echo \"Invalid HTTPS authorization directory permissions\" >&2; exit 54 ;;",
		"HTTPS authorization directory is writable without sticky protection",
		"authorization_file=\"$(mktemp /dev/shm/euryphos-authorization.XXXXXX)\"",
		"chmod 0600 \"$authorization_file\"",
		"IFS= read -r authorization_token",
		"header = \"Authorization: Bearer %s\"",
		"unset authorization_token",
		"curl --config \"$authorization_file\"",
		"trap cleanup EXIT HUP INT TERM",
	} {
		if !strings.Contains(command, required) {
			t.Errorf("bearer request command missing %q", required)
		}
	}
	ordered := []string{
		"authorization_fs=\"$(stat -f -c %T /dev/shm 2>/dev/null)\"",
		"[ \"$authorization_fs\" = \"tmpfs\" ]",
		"authorization_owner=\"$(stat -c %u /dev/shm 2>/dev/null)\"",
		"[ \"$authorization_owner\" = \"0\" ]",
		"authorization_mode=\"$(stat -c %a /dev/shm 2>/dev/null)\"",
		"authorization_mode_value=$((0$authorization_mode))",
		"authorization_mode_value & 0022",
		"authorization_mode_value & 01000",
		"authorization_file=\"$(mktemp /dev/shm/euryphos-authorization.XXXXXX)\"",
	}
	last := -1
	for _, fragment := range ordered {
		at := strings.Index(command, fragment)
		if at <= last {
			t.Fatalf("bearer tmpfs verification must precede file creation; fragment %q at %d after %d", fragment, at, last)
		}
		last = at
	}
	for _, forbidden := range []string{
		"Authorization: Bearer " + strings.Repeat("a", 64),
		"--header \"Authorization: Bearer ",
		"authorization_token=",
	} {
		if strings.Contains(command, forbidden) {
			t.Errorf("bearer request command exposes credential material via %q", forbidden)
		}
	}
}
