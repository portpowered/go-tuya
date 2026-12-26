package tuya_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/portpowered/go-tuya/pkg/tuya"
)

// queryRoom answers one room request with the given response body.
func queryRoom(t *testing.T, body string) (tuya.QueryDeviceRoomResponse, error) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		if want := "/v1.0/m/thing/ha/device-1/room"; request.Method != http.MethodGet || request.URL.Path != want {
			t.Errorf("request = %s %s, want GET %s", request.Method, request.URL.Path, want)
		}

		_, _ = responseWriter.Write([]byte(body))
	}))
	defer server.Close()

	client, err := tuya.NewClient(tuya.WithClientID("synthetic-client"), tuya.WithCloudAPIURL(server.URL), tuya.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}

	session := client.NewSession(tuya.Tokens{AccessToken: "synthetic-access", RefreshToken: "synthetic-refresh", ExpireTime: 0})

	var request tuya.QueryDeviceRoomRequest

	request.DeviceID = "device-1"

	response, err := session.HomeService.QueryDeviceRoom(context.Background(), request)
	if err != nil {
		return response, fmt.Errorf("query device room: %w", err)
	}

	return response, nil
}

func TestQueryDeviceRoomReadsTheRoom(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		body string
		want tuya.Room
	}{
		"number":       {`{"success":true,"result":{"id":30012345,"name":"Kitchen","displayOrder":2}}`, tuya.Room{ID: "30012345", Name: "Kitchen", DisplayOrder: 2}},
		"text":         {`{"success":true,"result":{"id":"room-1","name":"Kitchen"}}`, tuya.Room{ID: "room-1", Name: "Kitchen", DisplayOrder: 0}},
		"without name": {`{"success":true,"result":{"id":1}}`, tuya.Room{ID: "1", Name: "", DisplayOrder: 0}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := queryRoom(t, test.body)
			if err != nil || got.Room == nil || *got.Room != test.want {
				t.Fatalf("QueryDeviceRoom = %+v, %v, want %+v", got.Room, err, test.want)
			}
		})
	}
}

func TestQueryDeviceRoomOfADeviceInNoRoom(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"success":true}`, `{"success":true,"result":null}`, `{"success":true,"result":{}}`, `{"success":true,"result":""}`,
	} {
		got, err := queryRoom(t, body)
		if err != nil || got.Room != nil {
			t.Errorf("QueryDeviceRoom for %s = %+v, %v, want no room", body, got.Room, err)
		}
	}
}

func TestQueryDeviceRoomRefusesARoomWithoutIdentifier(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"success":true,"result":{"name":"Kitchen"}}`,
		`{"success":true,"result":{"id":"","name":"Kitchen"}}`,
		`{"success":true,"result":{"id":1.5,"name":"Kitchen"}}`,
		`{"success":true,"result":{"id":1234567890123456789,"name":"Kitchen"}}`,
		`{"success":true,"result":{"roomId":5,"roomName":"Kitchen"}}`,
		`{"success":true,"result":{"id":true,"name":"Kitchen"}}`,
	} {
		_, err := queryRoom(t, body)

		var clientErr *tuya.ClientError
		if !errors.As(err, &clientErr) || clientErr.Kind != tuya.ErrorProtocol {
			t.Errorf("QueryDeviceRoom for %s = %v, want a protocol error", body, err)
		}
	}
}

func TestQueryDeviceRoomReportsARefusal(t *testing.T) {
	t.Parallel()

	_, err := queryRoom(t, `{"success":false,"code":"1106","msg":"permission deny"}`)

	var clientErr *tuya.ClientError
	if !errors.As(err, &clientErr) {
		t.Fatalf("QueryDeviceRoom = %v, want a client error", err)
	}
}
