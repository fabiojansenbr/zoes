package proto

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

var cloudServerGolden = map[string]any{
	"cloud_status_signed_out": NewCloudStatus("", false, "", "", nil, ""),
	"cloud_status_pending": NewCloudStatus("", false, "", "", &CloudPending{UserCode: "ABCD-EFGH", VerificationURI: "https://api.zoes.app/device",
		VerificationURIComplete: "https://api.zoes.app/device?code=ABCD-EFGH", ExpiresAt: 1800000600000}, ""),
	"cloud_status_signed_in": NewCloudStatus("c1", true, "https://api.zoes.app", "dev-1", nil, ""),
	"cloud_status_failed":    NewCloudStatus("", false, "", "", nil, "the code expired before it was approved; run login again"),
	"cloud_login": NewCloudLogin("c2", CloudPending{UserCode: "ABCD-EFGH", VerificationURI: "https://api.zoes.app/device",
		VerificationURIComplete: "https://api.zoes.app/device?code=ABCD-EFGH", ExpiresAt: 1800000600000}),
	"cloud_machines": NewCloudMachines("c3", []CloudMachine{
		{HostID: "7f3a", Name: "Studio", PublicKey: "MFkw", Addresses: []string{"100.64.0.5", "192.168.1.20"}, UpdatedAt: 1800000000000},
		{HostID: "9b1c", Name: "devbox", PublicKey: "MFkx", Addresses: []string{}, UpdatedAt: 1800000000000},
	}),
}

func TestCloudServerFramesAreExactlyTheJSONTheDesktopReads(t *testing.T) {
	for name, c := range map[string]struct {
		msg  any
		want string
	}{
		"signed out": {NewCloudStatus("c1", false, "", "", nil, ""),
			`{"type":"cloud.status","id":"c1","signedIn":false,"apiUrl":"","deviceId":""}`},
		"pending": {NewCloudStatus("c2", false, "", "", &CloudPending{UserCode: "ABCD-EFGH", VerificationURI: "https://api.zoes.app/device", ExpiresAt: 1800000600000}, ""),
			`{"type":"cloud.status","id":"c2","signedIn":false,"apiUrl":"","deviceId":"","pending":{"userCode":"ABCD-EFGH","verificationUri":"https://api.zoes.app/device","expiresAt":1800000600000}}`},
		"signed in, pushed": {NewCloudStatus("", true, "https://api.zoes.app", "dev-1", nil, ""),
			`{"type":"cloud.status","signedIn":true,"apiUrl":"https://api.zoes.app","deviceId":"dev-1"}`},
		"failed": {NewCloudStatus("", false, "", "", nil, "the code expired before it was approved; run login again"),
			`{"type":"cloud.status","signedIn":false,"apiUrl":"","deviceId":"","error":"the code expired before it was approved; run login again"}`},
		"login": {NewCloudLogin("c3", CloudPending{UserCode: "ABCD-EFGH", VerificationURI: "https://api.zoes.app/device", VerificationURIComplete: "https://api.zoes.app/device?code=ABCD-EFGH", ExpiresAt: 1800000600000}),
			`{"type":"cloud.login","id":"c3","userCode":"ABCD-EFGH","verificationUri":"https://api.zoes.app/device","verificationUriComplete":"https://api.zoes.app/device?code=ABCD-EFGH","expiresAt":1800000600000}`},
		"login without a complete link": {NewCloudLogin("c4", CloudPending{UserCode: "ABCD-EFGH", VerificationURI: "https://api.zoes.app/device", ExpiresAt: 1800000600000}),
			`{"type":"cloud.login","id":"c4","userCode":"ABCD-EFGH","verificationUri":"https://api.zoes.app/device","expiresAt":1800000600000}`},
		"machines": {NewCloudMachines("c5", []CloudMachine{{HostID: "7f3a", Name: "Mingo's Mac", PublicKey: "MFkw", Addresses: []string{"100.64.0.5"}, UpdatedAt: 1800000000000}}),
			`{"type":"cloud.machines","id":"c5","machines":[{"hostId":"7f3a","name":"Mingo's Mac","publicKey":"MFkw","addresses":["100.64.0.5"],"updatedAt":1800000000000}]}`},
		"minted token":    {NewCloudToken("c7", "a.b.c", 1800000900000), `{"type":"cloud.token","id":"c7","token":"a.b.c","expiresAt":1800000900000}`},
		"refreshed token": {NewCloudTokenRefreshed("c8", 1800000900000), `{"type":"cloud.token","id":"c8","expiresAt":1800000900000}`},
		"no machines":     {NewCloudMachines("c6", nil), `{"type":"cloud.machines","id":"c6","machines":[]}`},
	} {
		got, err := json.Marshal(c.msg)
		if err != nil || string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s (%v)", name, got, c.want, err)
		}
	}
}

func TestTheDesktopsCloudVerbsDecode(t *testing.T) {
	for _, raw := range []string{
		`{"type":"cloud.status","id":"c1"}`,
		`{"type":"cloud.login","id":"c2"}`,
		`{"type":"cloud.login","id":"c3","api":"https://api.zoes.app"}`,
		`{"type":"cloud.logout","id":"c4"}`,
		`{"type":"cloud.machines","id":"c5"}`,
		`{"type":"cloud.cancel","id":"c6"}`,
		`{"type":"cloud.token","id":"c7","hostId":"7f3a"}`,
		`{"type":"cloud.token","id":"c8","token":"a.b.c"}`,
	} {
		if _, err := DecodeClient([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestTheServerOffersTheCloudCap(t *testing.T) {
	_, caps, code := Negotiate(Range{Min: 3, Max: 3}, []string{CapCloud}, ServerCaps)
	if code != "" || !slices.Equal(caps, []string{CapCloud}) {
		t.Fatalf("caps %v, code %q", caps, code)
	}
}

func TestACloudVerbWithAWrongShapeIsMalformed(t *testing.T) {
	for _, raw := range []string{
		`{"type":"cloud.status"}`,
		`{"type":"cloud.login","id":"1","api":5}`,
		`{"type":"cloud.login","id":"1","api":null}`,
		`{"type":"cloud.logout"}`,
		`{"type":"cloud.machines","id":null}`,
		`{"type":"cloud.cancel"}`,
		`{"type":"cloud.token","id":"1"}`,
		`{"type":"cloud.token","id":"1","hostId":"h","token":"a.b.c"}`,
		`{"type":"cloud.token","id":"1","hostId":""}`,
		`{"type":"cloud.token","id":"1","token":""}`,
		`{"type":"cloud.token","id":"1","hostId":5}`,
		`{"type":"cloud.token","id":"1","hostId":"` + strings.Repeat("h", 129) + `"}`,
		`{"type":"cloud.token","id":"1","token":"` + strings.Repeat("t", 4097) + `"}`,
	} {
		if _, err := DecodeClient([]byte(raw)); err != ErrMalformed {
			t.Errorf("%s: got %v, want ErrMalformed", raw, err)
		}
	}
}

func TestCloudLoginTakesAnOptionalApi(t *testing.T) {
	m, err := DecodeClient([]byte(`{"type":"cloud.login","id":"1","api":"http://127.0.0.1:9"}`))
	if err != nil || m.API != "http://127.0.0.1:9" {
		t.Fatalf("%+v, %v", m, err)
	}
	if m, err = DecodeClient([]byte(`{"type":"cloud.login","id":"1"}`)); err != nil || m.API != "" {
		t.Fatalf("%+v, %v", m, err)
	}
}
