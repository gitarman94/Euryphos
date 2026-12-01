package main

import "testing"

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
