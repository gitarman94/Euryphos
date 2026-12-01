package main

import "testing"

func TestNATSEnabledFromEnvironment(t *testing.T) {
	cases := []struct {
		value string
		want bool
		wantErr bool
	}{
		{value: "", want: false},
		{value: "false", want: false},
		{value: "0", want: false},
		{value: "no", want: false},
		{value: "true", want: true},
		{value: "1", want: true},
		{value: "yes", want: true},
		{value: "maybe", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("EURYPHOS_NATS_ENABLED", tc.value)
			got, err := natsEnabledFromEnvironment()
			if tc.wantErr {
				if err == nil {
					t.Fatal("invalid NATS enablement value was accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("NATS enabled = %t, want %t", got, tc.want)
			}
		})
	}
}
