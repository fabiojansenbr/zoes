package proto

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

var cloudServerGolden = map[string]any{
	"cloud_status_signed_out": NewCloudStatus("", false, "", "", "Lena's MacBook Pro", nil, "", nil, nil),
	"cloud_status_pending": NewCloudStatus("", false, "", "", "Lena's MacBook Pro", &CloudPending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device",
		VerificationURIComplete: "https://api.zoes.app/device?code=WDJ-MJH", ExpiresAt: 1800000600000}, "", nil, nil),
	"cloud_status_signed_in": NewCloudStatus("c1", true, "https://api.zoes.app", "dev-1", "Lena's MacBook Pro", nil, "",
		&CloudAccount{Login: "lena-okafor", Provider: "github", Since: 1795478400000}, nil),
	"cloud_status_failed": NewCloudStatus("", false, "", "", "Lena's MacBook Pro", nil, "the api answered 500", nil, nil),
	"cloud_status_signed_out_by": NewCloudStatus("", false, "", "", "Lena's MacBook Pro", nil, "", nil,
		&CloudSignedOut{By: ptr("Lena's iPhone"), At: 1796288400000}),
	"cloud_status_signed_out_by_itself": NewCloudStatus("", false, "", "", "Lena's MacBook Pro", nil, "", nil, &CloudSignedOut{At: 1796288400000}),
	"cloud_login": NewCloudLogin("c2", CloudPending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device",
		VerificationURIComplete: "https://api.zoes.app/device?code=WDJ-MJH", ExpiresAt: 1800000600000}),
	"cloud_machines": NewCloudMachines("c3", []CloudMachine{
		{HostID: "7f3a", Name: "home-imac", PublicKey: "MFkw", Addresses: []string{"100.64.0.5", "192.168.1.20"}, UpdatedAt: 1800000000000,
			OS: "macOS 14.7", LastSeenAt: 1800000100000, Route: ptr("relay")},
		{HostID: "9b1c", Name: "studio-mini", PublicKey: "MFkx", Addresses: []string{}, UpdatedAt: 1800000000000},
	}, CloudRelay{Used: 1, Limit: 2}, ""),
	"cloud_machines_relay_full": NewCloudMachines("c4", []CloudMachine{
		{HostID: "7f3a", Name: "home-imac", PublicKey: "MFkw", Addresses: []string{}, UpdatedAt: 1800000000000, Route: ptr("relay")},
	}, CloudRelay{Used: 2, Limit: 2}, RefusedRelayFull),
	"cloud_devices": NewCloudDevices("c5", []CloudDevice{
		{ID: "d1", Kind: "desktop", Name: "Lena's MacBook Pro", LastSeenAt: 1800000100000, Current: true},
		{ID: "d2", Kind: "phone", Name: "Lena's iPhone", LastSeenAt: 1800000000000},
	}),
}

func TestCloudServerFramesAreExactlyTheJSONTheDesktopReads(t *testing.T) {
	route := func(r string) *string { return &r }
	by := "Work Laptop"
	for name, c := range map[string]struct {
		msg  any
		want string
	}{
		"signed out": {NewCloudStatus("c1", false, "", "", "Mingo's Mac", nil, "", nil, nil),
			`{"type":"cloud.status","id":"c1","signedIn":false,"apiUrl":"","deviceId":"","deviceName":"Mingo's Mac"}`},
		"pending": {NewCloudStatus("c2", false, "", "", "Mingo's Mac", &CloudPending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device", ExpiresAt: 1800000600000}, "", nil, nil),
			`{"type":"cloud.status","id":"c2","signedIn":false,"apiUrl":"","deviceId":"","deviceName":"Mingo's Mac","pending":{"userCode":"WDJ-MJH","verificationUri":"https://api.zoes.app/device","expiresAt":1800000600000}}`},
		"signed in, pushed": {NewCloudStatus("", true, "https://api.zoes.app", "dev-1", "Mingo's Mac", nil, "", &CloudAccount{Login: "mingo023", Provider: "github", Since: 1796119200000}, nil),
			`{"type":"cloud.status","signedIn":true,"apiUrl":"https://api.zoes.app","deviceId":"dev-1","deviceName":"Mingo's Mac","account":{"login":"mingo023","provider":"github","since":1796119200000}}`},
		"failed": {NewCloudStatus("", false, "", "", "Mingo's Mac", nil, "the api answered 500", nil, nil),
			`{"type":"cloud.status","signedIn":false,"apiUrl":"","deviceId":"","deviceName":"Mingo's Mac","error":"the api answered 500"}`},
		"signed out by another device": {NewCloudStatus("", false, "", "", "Mingo's Mac", nil, "", nil, &CloudSignedOut{By: &by, At: 1796288400000}),
			`{"type":"cloud.status","signedIn":false,"apiUrl":"","deviceId":"","deviceName":"Mingo's Mac","signedOut":{"by":"Work Laptop","at":1796288400000}}`},
		"signed out by no one named": {NewCloudStatus("", false, "", "", "Mingo's Mac", nil, "", nil, &CloudSignedOut{At: 1796288400000}),
			`{"type":"cloud.status","signedIn":false,"apiUrl":"","deviceId":"","deviceName":"Mingo's Mac","signedOut":{"by":null,"at":1796288400000}}`},
		"login": {NewCloudLogin("c3", CloudPending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device", VerificationURIComplete: "https://api.zoes.app/device?code=WDJ-MJH", ExpiresAt: 1800000600000}),
			`{"type":"cloud.login","id":"c3","userCode":"WDJ-MJH","verificationUri":"https://api.zoes.app/device","verificationUriComplete":"https://api.zoes.app/device?code=WDJ-MJH","expiresAt":1800000600000}`},
		"login without a complete link": {NewCloudLogin("c4", CloudPending{UserCode: "WDJ-MJH", VerificationURI: "https://api.zoes.app/device", ExpiresAt: 1800000600000}),
			`{"type":"cloud.login","id":"c4","userCode":"WDJ-MJH","verificationUri":"https://api.zoes.app/device","expiresAt":1800000600000}`},
		"machines": {NewCloudMachines("c5", []CloudMachine{
			{HostID: "7f3a", Name: "Mingo's Mac", PublicKey: "MFkw", Addresses: []string{"100.64.0.5"}, UpdatedAt: 1800000000000, OS: "macOS 15.1", LastSeenAt: 1800000100000, Route: route("relay")},
			{HostID: "9b2c", Name: "Build box", PublicKey: "MFkx", Addresses: []string{}, UpdatedAt: 1800000000000}}, CloudRelay{Used: 1, Limit: 2}, ""),
			`{"type":"cloud.machines","id":"c5","machines":[{"hostId":"7f3a","name":"Mingo's Mac","publicKey":"MFkw","addresses":["100.64.0.5"],"updatedAt":1800000000000,"os":"macOS 15.1","lastSeenAt":1800000100000,"route":"relay"},{"hostId":"9b2c","name":"Build box","publicKey":"MFkx","addresses":[],"updatedAt":1800000000000,"route":null}],"relay":{"used":1,"limit":2}}`},
		"no machines":   {NewCloudMachines("c6", nil, CloudRelay{Limit: 2}, ""), `{"type":"cloud.machines","id":"c6","machines":[],"relay":{"used":0,"limit":2}}`},
		"relay refused": {NewCloudMachines("c7", nil, CloudRelay{Used: 2, Limit: 2}, "relay_full"), `{"type":"cloud.machines","id":"c7","machines":[],"relay":{"used":2,"limit":2},"refused":"relay_full"}`},
		"devices": {NewCloudDevices("c8", []CloudDevice{{ID: "d1", Kind: "desktop", Name: "Mingo's Mac", LastSeenAt: 1800000100000, Current: true}, {ID: "d2", Kind: "phone", Name: "iPhone", LastSeenAt: 1800000000000}}),
			`{"type":"cloud.devices","id":"c8","devices":[{"id":"d1","kind":"desktop","name":"Mingo's Mac","lastSeenAt":1800000100000,"current":true},{"id":"d2","kind":"phone","name":"iPhone","lastSeenAt":1800000000000,"current":false}]}`},
		"no devices":      {NewCloudDevices("c9", nil), `{"type":"cloud.devices","id":"c9","devices":[]}`},
		"minted token":    {NewCloudToken("c7", "a.b.c", 1800000900000), `{"type":"cloud.token","id":"c7","token":"a.b.c","expiresAt":1800000900000}`},
		"refreshed token": {NewCloudTokenRefreshed("c8", 1800000900000), `{"type":"cloud.token","id":"c8","expiresAt":1800000900000}`},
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
		`{"type":"cloud.token","id":"c13","hostId":"7f3a"}`,
		`{"type":"cloud.token","id":"c14","token":"a.b.c"}`,
		`{"type":"cloud.route","id":"c7","hostId":"7f3a","route":"relay"}`,
		`{"type":"cloud.route","id":"c8","hostId":"7f3a","route":"relay","from":"9b2c"}`,
		`{"type":"cloud.route","id":"c9","hostId":"7f3a","route":"network"}`,
		`{"type":"cloud.deleteAccount","id":"c10"}`,
		`{"type":"cloud.devices","id":"c11"}`,
		`{"type":"cloud.revoke","id":"c12","deviceId":"d2"}`,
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
		`{"type":"cloud.route","id":"1","route":"relay"}`,
		`{"type":"cloud.route","id":"1","hostId":"","route":"relay"}`,
		`{"type":"cloud.route","id":"1","hostId":"h"}`,
		`{"type":"cloud.route","id":"1","hostId":"h","route":"carrier-pigeon"}`,
		`{"type":"cloud.route","id":"1","hostId":"h","route":null}`,
		`{"type":"cloud.route","id":"1","hostId":"h","route":"relay","from":5}`,
		`{"type":"cloud.deleteAccount"}`,
		`{"type":"cloud.devices","id":null}`,
		`{"type":"cloud.revoke","id":"1"}`,
		`{"type":"cloud.revoke","id":"1","deviceId":""}`,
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

func TestCloudRouteCarriesItsFields(t *testing.T) {
	m, err := DecodeClient([]byte(`{"type":"cloud.route","id":"1","hostId":"h1","route":"relay","from":"h2"}`))
	if err != nil || m.HostID != "h1" || m.Route != "relay" || m.From != "h2" {
		t.Fatalf("%+v, %v", m, err)
	}
	if m, err = DecodeClient([]byte(`{"type":"cloud.revoke","id":"1","deviceId":"d2"}`)); err != nil || m.DeviceID != "d2" {
		t.Fatalf("%+v, %v", m, err)
	}
}
