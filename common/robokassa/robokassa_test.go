package robokassa

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func cfg() Config { return Config{Login: "demo", Password1: "pass1", Password2: "pass2"} }

func sigOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("SignatureValue")
}

func TestPayURLSignature(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		p    Payment
		want string
	}{
		{"plain", cfg(), Payment{AmountMinor: 19900, InvID: 101},
			"751ad68c185b19761412b9bd6afc70d0"},
		{"shp sorted", cfg(), Payment{AmountMinor: 19900, InvID: 102,
			Extra: map[string]string{"user": "5", "Shp_item": "vpn-30"}},
			"742be58cd4728d44653ddd9b29d38697"},
		{"receipt", cfg(), Payment{AmountMinor: 19900, InvID: 103, Receipt: `{"items":[]}`},
			"9d4ecd3877c3a4ef30bee0101e8c1935"},
		{"sha256", Config{Login: "demo", Password1: "pass1", Algorithm: SHA256},
			Payment{AmountMinor: 19900, InvID: 101},
			"478098974ff5285a85e77329b9c54157227cb0b16c872d903828a874ce03bdfb"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := tc.cfg.PayURL(tc.p)
			if err != nil {
				t.Fatal(err)
			}
			if got := sigOf(t, raw); got != tc.want {
				t.Fatalf("signature = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestPayURLParams(t *testing.T) {
	c := cfg()
	c.Test = true
	c.BaseURL = "http://mock:8090/Merchant/Index.aspx"

	raw, err := c.PayURL(Payment{AmountMinor: 19900, InvID: 7, Description: "VPN", Email: "a@b.ru"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "http://mock:8090/Merchant/Index.aspx?") {
		t.Fatalf("base url not used: %s", raw)
	}

	q, _ := url.Parse(raw)
	v := q.Query()
	if v.Get("OutSum") != "199.00" || v.Get("InvId") != "7" || v.Get("IsTest") != "1" || v.Get("Email") != "a@b.ru" {
		t.Fatalf("unexpected params: %v", v)
	}
}

func TestPayURLRejectsBadInput(t *testing.T) {
	if _, err := cfg().PayURL(Payment{AmountMinor: 0, InvID: 1}); !errors.Is(err, ErrBadParam) {
		t.Fatalf("zero amount: %v", err)
	}
	if _, err := cfg().PayURL(Payment{AmountMinor: 100, InvID: 0}); !errors.Is(err, ErrBadParam) {
		t.Fatalf("zero invoice: %v", err)
	}
	if _, err := (Config{Login: "demo", Password1: "p", Algorithm: "crc32"}).PayURL(Payment{AmountMinor: 100, InvID: 1}); !errors.Is(err, ErrUnknownAlgo) {
		t.Fatalf("unknown algo: %v", err)
	}
}

func TestVerifyResult(t *testing.T) {
	good := url.Values{"OutSum": {"199.000000"}, "InvId": {"101"}, "SignatureValue": {"F3E591EEAC7CB8BC4EDF4DCB6E94D8DB"}}
	n, err := cfg().VerifyResult(good)
	if err != nil {
		t.Fatalf("valid notification rejected: %v", err)
	}
	if n.InvID != 101 || n.AmountMinor != 19900 || n.OutSum != "199.000000" {
		t.Fatalf("unexpected notification: %+v", n)
	}

	withShp := url.Values{"OutSum": {"199.000000"}, "InvId": {"102"}, "Shp_user": {"5"}, "Shp_item": {"vpn-30"},
		"SignatureValue": {"072ad87ee6310c9e5bfd6681a8fe9abc"}}
	n, err = cfg().VerifyResult(withShp)
	if err != nil {
		t.Fatalf("notification with Shp_* rejected: %v", err)
	}
	if n.Extra["Shp_item"] != "vpn-30" || n.Extra["Shp_user"] != "5" {
		t.Fatalf("extra params lost: %+v", n.Extra)
	}
}

func TestVerifyResultRejects(t *testing.T) {
	base := func() url.Values {
		return url.Values{"OutSum": {"199.000000"}, "InvId": {"101"}, "SignatureValue": {"f3e591eeac7cb8bc4edf4dcb6e94d8db"}}
	}

	tampered := base()
	tampered.Set("OutSum", "1.000000")
	if _, err := cfg().VerifyResult(tampered); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered amount: %v", err)
	}

	extra := base()
	extra.Set("Shp_user", "5")
	if _, err := cfg().VerifyResult(extra); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("added Shp_ param: %v", err)
	}

	missing := base()
	missing.Del("SignatureValue")
	if _, err := cfg().VerifyResult(missing); !errors.Is(err, ErrBadParam) {
		t.Fatalf("missing signature: %v", err)
	}

	// подпись пароля #1 не годится для ResultURL
	redirect := url.Values{"OutSum": {"199.000000"}, "InvId": {"101"}, "SignatureValue": {"af7944bf54e1f960a3d0f0644885882e"}}
	if _, err := cfg().VerifyResult(redirect); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("password1 signature accepted as result: %v", err)
	}
	if _, err := cfg().VerifyRedirect(redirect); err != nil {
		t.Fatalf("valid success redirect rejected: %v", err)
	}
}

func TestSums(t *testing.T) {
	ok := map[string]int64{"199": 19900, "199.5": 19950, "199.50": 19950, "199.000000": 19900, "0.01": 1, "0.010000": 1}
	for in, want := range ok {
		got, err := ParseSum(in)
		if err != nil || got != want {
			t.Errorf("ParseSum(%q) = %d, %v; want %d", in, got, err, want)
		}
	}

	for _, in := range []string{"", ".5", "abc", "-1", "1,5", "199.001", "199.0000001", "99999999999999999999"} {
		if _, err := ParseSum(in); !errors.Is(err, ErrBadAmount) {
			t.Errorf("ParseSum(%q) must fail, got %v", in, err)
		}
	}

	if FormatSum(19900) != "199.00" || FormatSum(5) != "0.05" || FormatSum(123456) != "1234.56" {
		t.Errorf("FormatSum broken")
	}
}
