package protocol

import "testing"

func TestDecodeNotificationRequest(t *testing.T) {
	req, err := DecodeNotificationRequest([]byte(`{"to":["work"],"plain":"hello"}`))
	if err != nil {
		t.Fatalf("DecodeNotificationRequest() error = %v", err)
	}
	if req.Plain != "hello" || len(req.To) != 1 || req.To[0] != "work" {
		t.Fatalf("unexpected request: %#v", req)
	}
}

func TestDecodeNotificationRequestRejectsUnknownFields(t *testing.T) {
	_, err := DecodeNotificationRequest([]byte(`{"plain":"hello","title":"nope"}`))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestValidateRequiresPlain(t *testing.T) {
	err := NotificationRequest{Plain: " "}.Validate()
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestNormalizeResultKeepsEmptyArrays(t *testing.T) {
	result := NormalizeResult(Result{OK: true})
	if result.Sent == nil || result.Failed == nil {
		t.Fatalf("result = %#v", result)
	}
}
