package netinfo

import "testing"

func TestPersianISPNames(t *testing.T) {
	for isp, want := range map[string]string{
		"MTN Irancell": "ایرانسل",
		"Mobile Communication Company of Iran PLC": "همراه اول",
		"Atlantic.Net":                       "", // "tic" inside a word is not TIC
		"Hetzner Online GmbH":                "",
		"Iran Telecommunication Company PJS": "مخابرات",
		"TIC":                                "زیرساخت",
	} {
		if got := withFa(Info{ISP: isp}).ISPFa; got != want {
			t.Errorf("%q: %q, want %q", isp, got, want)
		}
	}
}
