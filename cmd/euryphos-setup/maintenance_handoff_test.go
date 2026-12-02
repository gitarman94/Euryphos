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
