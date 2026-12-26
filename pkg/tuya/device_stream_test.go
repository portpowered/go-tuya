package tuya_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/portpowered/go-tuya/pkg/tuya"
)

const streamCamera = "camera-1"

// allocateStream answers one allocation with the given response body, or fails the test when the request is not the
// SDK's.
func allocateStream(t *testing.T, request tuya.GetDeviceStreamAllocateRequest, body string) (tuya.GetDeviceStreamAllocateResponse, int, error) {
	t.Helper()

	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, received *http.Request) {
		calls++

		if want := "/v1.0/m/ipc/camera-1/stream/actions/allocate"; received.Method != http.MethodPost || received.URL.Path != want {
			t.Errorf("request = %s %s, want POST %s", received.Method, received.URL.Path, want)
		}

		_, _ = responseWriter.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	client, err := tuya.NewClient(tuya.WithClientID("synthetic-client"), tuya.WithCloudAPIURL(server.URL), tuya.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}

	session := client.NewSession(tuya.Tokens{AccessToken: "synthetic-access", RefreshToken: "synthetic-refresh", ExpireTime: 0})
	response, err := session.DevicesService.GetDeviceStreamAllocate(context.Background(), request)

	return response, calls, err //nolint:wrapcheck // The tests inspect the library's own error.
}

func rtspRequest() tuya.GetDeviceStreamAllocateRequest {
	var request tuya.GetDeviceStreamAllocateRequest

	request.DeviceID, request.Type = streamCamera, tuya.StreamTypeRTSP

	return request
}

func TestGetDeviceStreamAllocateReturnsTheAddress(t *testing.T) {
	t.Parallel()

	const address = "rtsps://stream.example.invalid:443/v1/camera"

	body, err := json.Marshal(map[string]any{"success": true, "result": map[string]string{"url": address}})
	if err != nil {
		t.Fatal(err)
	}

	response, _, err := allocateStream(t, rtspRequest(), string(body))
	if err != nil || response.StreamURL != address {
		t.Fatalf("GetDeviceStreamAllocate() = %+v, %v", response, err)
	}
}

func TestGetDeviceStreamAllocateFailures(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		body string
		kind tuya.ErrorKind
		code string
	}{
		"camera asleep":    {`{"success":false,"code":-9999999,"msg":"Remote api run unknown failed"}`, tuya.ErrorProvider, "-9999999"},
		"no result":        {`{"success":true}`, tuya.ErrorProtocol, ""},
		"empty address":    {`{"success":true,"result":{"url":""}}`, tuya.ErrorProtocol, ""},
		"result is no map": {`{"success":true,"result":[]}`, tuya.ErrorProtocol, ""},
		"refused with address": {`{"success":false,"code":1106,"msg":"rtsps://stream.example.invalid","result":{"url":"rtsps://stream.example.invalid"}}`,
			tuya.ErrorProvider, "1106"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, _, err := allocateStream(t, rtspRequest(), test.body)

			var failure *tuya.ClientError
			if !errors.As(err, &failure) || failure.Kind != test.kind {
				t.Fatalf("error = %v, want kind %v", err, test.kind)
			}

			var refusal *tuya.APIError
			if test.code != "" && (!errors.As(err, &refusal) || refusal.ProviderCode() != test.code) {
				t.Fatalf("error = %v, want code %s", err, test.code)
			}

			if strings.Contains(err.Error(), "stream.example.invalid") {
				t.Fatal("the error text contains the stream address")
			}
		})
	}
}

func TestGetDeviceStreamAllocateRefusesIncompleteRequests(t *testing.T) {
	t.Parallel()

	noDevice, unknownType := rtspRequest(), rtspRequest()
	noDevice.DeviceID, unknownType.Type = "", "webrtc"

	for name, request := range map[string]tuya.GetDeviceStreamAllocateRequest{"no device": noDevice, "unknown type": unknownType} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, calls, err := allocateStream(t, request, `{}`)
			if err == nil || calls != 0 {
				t.Fatalf("error = %v after %d calls, want an error without a call", err, calls)
			}
		})
	}
}
