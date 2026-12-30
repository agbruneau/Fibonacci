package cert

import (
	"encoding/json"
	"testing"
)

func TestDecodeJSONRejectsNullAndCaseInsensitiveCrossKeys(t *testing.T) {
	t.Parallel()

	if _, err := DecodeJSON([]byte("null")); err == nil {
		t.Errorf("DecodeJSON(\"null\") unexpectedly succeeded; expected non-object JSON rejection")
	}

	cLucas, err := DecodeJSON([]byte(legacyCPUV12LucasJSON))
	if err != nil {
		t.Fatalf("DecodeJSON(v1.2 lucas): %v", err)
	}
	rawLucas, err := EncodeJSON(cLucas)
	if err != nil {
		t.Fatalf("EncodeJSON(v1.2 lucas): %v", err)
	}

	var mLucas map[string]json.RawMessage
	if uErr := json.Unmarshal(rawLucas, &mLucas); uErr != nil {
		t.Fatalf("Unmarshal rawLucas: %v", uErr)
	}
	mLucas["Bitlen"] = json.RawMessage("0")
	badLucas, _ := json.Marshal(mLucas)
	if decoded, dErr := DecodeJSON(badLucas); dErr == nil {
		vErr := Verify(decoded, VerifyOptions{})
		t.Errorf("DecodeJSON accepted capitalized Fibonacci key \"Bitlen\":0 in v1.2 lucas (Verify err=%v)", vErr)
	}

	cV11, err := DecodeJSON([]byte(legacyCPUV11F1000JSON))
	if err != nil {
		t.Fatalf("DecodeJSON(v1.1): %v", err)
	}
	rawV11, err := EncodeJSON(cV11)
	if err != nil {
		t.Fatalf("EncodeJSON(v1.1): %v", err)
	}

	var mV11 map[string]json.RawMessage
	if err := json.Unmarshal(rawV11, &mV11); err != nil {
		t.Fatalf("Unmarshal rawV11: %v", err)
	}
	mV11["Sequence"] = json.RawMessage(`""`)
	badV11, _ := json.Marshal(mV11)
	if decoded, err := DecodeJSON(badV11); err == nil {
		vErr := Verify(decoded, VerifyOptions{})
		t.Errorf("DecodeJSON accepted capitalized v1.2 key \"Sequence\":\"\" in v1.1 (Verify err=%v)", vErr)
	}
}
