package webhook

import "testing"

func TestSign(t *testing.T) {
	secret := "whsec_testsecret1234567890abcdef"
	payload := []byte(`[{"type":"install","id":"inst_1"}]`)
	const want = "t=1700000000,v1=04a0d75c314cb5fba47248fd60fb49cf8aa9ca08ceb13d843b6b7d06931098ed"
	if got := Sign(payload, secret, 1700000000); got != want {
		t.Errorf("Sign = %q; want %q", got, want)
	}
}
