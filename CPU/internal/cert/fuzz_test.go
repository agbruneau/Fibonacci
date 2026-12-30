package cert

import "testing"

func FuzzDecodeJSON(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"cert_version":"titancert-v1","protocol_version":4,"n":0,"bitlen":0,"limbs":0}`))
	f.Add([]byte(`{"cert_version":"titancert-v1.2","protocol_version":4,"sequence":"lucas","lucas_bitlen":2,"lucas_limbs":1}`))
	f.Add([]byte(`{"unknown":1}`))
	f.Add([]byte(`{"cert_version":"titancert-v1"} {}`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		c, err := DecodeJSON(raw)
		if err != nil {
			return
		}
		_, _ = ComputeSHA256(c)
		_, _ = EncodeJSON(c)
	})
}
