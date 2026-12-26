package tuya

import (
	"context"
	"crypto/md5" // #nosec G501 -- synthetic route tests reproduce Tuya's protocol-mandated request-key derivation.
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Repeated values stay test-local so synthetic fixtures remain independent of production constants.
const (
	routeFixtureCode                        = "code"
	routeFixtureDevice1                     = "device-1"
	routeFixtureHome1                       = "home-1"
	routeFixtureRoom                        = "/v1.0/m/thing/ha/device-1/room"
	routeFixtureSwitch                      = "switch"
	routeFixtureSyntheticAccess             = "synthetic-access"
	routeFixtureUser2                       = "user-2"
	routeFixtureV10DevicesDevice1           = "/v1.0/devices/device-1"
	routeFixtureV10DevicesDevice1UsersUser2 = "/v1.0/devices/device-1/users/user-2"
	routeFixtureV10MLifeHaHomeDevices       = "/v1.0/m/life/ha/home/devices"
	routeFixtureV10MLifeHaDevicesDetail     = "/v1.0/m/life/ha/devices/detail"
)

// encryptedJSON is a result that the server encrypts as it is.
type encryptedJSON string

func expectNoRoom(t *testing.T, session *Session) {
	t.Helper()

	got, err := session.HomeService.QueryDeviceRoom(context.Background(), QueryDeviceRoomRequest{DeviceID: routeFixtureDevice1})
	if err != nil || got.Room != nil {
		t.Fatalf("QueryDeviceRoom = %+v, %v, want no room", got.Room, err)
	}
}

// These hand-authored responses exercise the public operation mapping and
// request routes. They are synthetic and are not Tuya account captures.
//
//nolint:cyclop,funlen,gocognit,gocyclo,maintidx // The exhaustive route matrix keeps each route paired with its response assertion.
func TestSyntheticDeviceAndHomeRoutes(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	device := map[string]any{"id": routeFixtureDevice1, "name": "Desk lamp", "category": "dj"}

	tests := []struct {
		name   string
		method string
		path   string
		result any
		run    func(*testing.T, *Session)
	}{
		{"homes", http.MethodGet, "/v1.0/m/life/users/homes", []any{map[string]any{"ownerId": routeFixtureHome1, "name": "Home"}}, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.HomeService.QueryHomes(ctx, QueryHomesRequest{})
			if err != nil || len(got.Results) != 1 || got.Results[0].ID != routeFixtureHome1 {
				t.Fatalf("QueryHomes = %+v, %v", got, err)
			}
		}},
		{"room", http.MethodGet, routeFixtureRoom, encryptedJSON(`{"id":3001,"name":"Kitchen","displayOrder":1}`), func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.HomeService.QueryDeviceRoom(ctx, QueryDeviceRoomRequest{DeviceID: routeFixtureDevice1})
			if err != nil || got.Room == nil || *got.Room != (Room{ID: "3001", Name: "Kitchen", DisplayOrder: 1}) {
				t.Fatalf("QueryDeviceRoom = %+v, %v", got.Room, err)
			}
		}},
		{"no room, empty plaintext", http.MethodGet, routeFixtureRoom, encryptedJSON(""), expectNoRoom},
		{"no room, empty text", http.MethodGet, routeFixtureRoom, encryptedJSON(`""`), expectNoRoom},
		{"no room, null", http.MethodGet, routeFixtureRoom, encryptedJSON("null"), expectNoRoom},
		{"home devices", http.MethodGet, routeFixtureV10MLifeHaHomeDevices, []any{device}, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.QueryDevicesByHome(ctx, QueryDevicesByHomeRequest{HomeID: routeFixtureHome1})
			if err != nil || len(got.Results) != 1 || got.Results[0].ID != routeFixtureDevice1 {
				t.Fatalf("QueryDevicesByHome = %+v, %v", got, err)
			}
		}},
		{"home assistant devices", http.MethodGet, routeFixtureV10MLifeHaHomeDevices, []any{device}, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.QueryDevicesByHomeAssistantDevices(ctx, QueryDevicesByHomeRequest{HomeID: routeFixtureHome1})
			if err != nil || len(got.Results) != 1 || got.Results[0].ID != routeFixtureDevice1 {
				t.Fatalf("QueryDevicesByHomeAssistantDevices = %+v, %v", got, err)
			}
		}},
		{"devices by IDs", http.MethodGet, routeFixtureV10MLifeHaDevicesDetail, []any{device}, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.QueryDevicesByIDs(ctx, QueryDevicesByIDsRequest{DeviceIDs: []string{routeFixtureDevice1}})
			if err != nil || len(got.Results) != 1 || got.Results[0].ID != routeFixtureDevice1 {
				t.Fatalf("QueryDevicesByIDs = %+v, %v", got, err)
			}
		}},
		{"command", http.MethodPost, "/v1.1/m/thing/device-1/commands", true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.SendCommands(ctx, SendCommandsRequest{
				DeviceID: routeFixtureDevice1,
				Commands: []Command{{Code: routeFixtureSwitch, Value: true}},
			})
			if err != nil || !got.Result {
				t.Fatalf("SendCommands = %+v, %v", got, err)
			}
		}},
		{"device status", http.MethodGet, "/v1.0/m/life/devices/device-1/status", map[string]any{"dpStatusRelationDTOS": []any{}}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.QueryDeviceStatus(ctx, QueryDeviceStatusRequest{DeviceID: routeFixtureDevice1}); err != nil {
				t.Fatal(err)
			}
		}},
		{"device specification", http.MethodGet, "/v1.1/m/life/device-1/specifications", map[string]any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.QueryDeviceSpecification(ctx, QueryDeviceSpecificationRequest{DeviceID: routeFixtureDevice1}); err != nil {
				t.Fatal(err)
			}
		}},
		{"device details", http.MethodGet, routeFixtureV10DevicesDevice1, device, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.GetDeviceDetails(ctx, GetDeviceDetailsRequest{DeviceID: routeFixtureDevice1})
			if err != nil || got.Device.ID != routeFixtureDevice1 {
				t.Fatalf("GetDeviceDetails = %+v, %v", got, err)
			}
		}},
		{"devices by user", http.MethodGet, "/v1.0/users/user-1/devices", []any{device}, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.QueryDevicesByUser(ctx, QueryDevicesByUserRequest{UID: "user-1"})
			if err != nil || len(got.Devices) != 1 || got.Devices[0].ID != routeFixtureDevice1 {
				t.Fatalf("QueryDevicesByUser = %+v, %v", got, err)
			}
		}},
		{"global devices", http.MethodGet, "/v1.0/devices", map[string]any{"total": 1, "last_id": "next", "devices": []any{device}}, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.QueryDevices(ctx, QueryDevicesRequest{PageNo: 1, PageSize: 10})
			if err != nil || got.Total != 1 || len(got.Devices) != 1 || got.Devices[0].ID != routeFixtureDevice1 {
				t.Fatalf("QueryDevices = %+v, %v", got, err)
			}
		}},
		{"rename function", http.MethodPut, "/v1.0/devices/device-1/functions/switch", true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.UpdateDeviceFunctionName(ctx, UpdateDeviceFunctionNameRequest{
				DeviceID:     routeFixtureDevice1,
				FunctionCode: routeFixtureSwitch,
				Name:         "Power",
			})
			if err != nil || !got.Result {
				t.Fatalf("UpdateDeviceFunctionName = %+v, %v", got, err)
			}
		}},
		{"reset device", http.MethodPut, "/v1.0/devices/device-1/reset-factory", true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.ResetDeviceFactoryDefaults(ctx, ResetDeviceFactoryDefaultsRequest{DeviceID: routeFixtureDevice1})
			if err != nil || !got.Result {
				t.Fatalf("ResetDeviceFactoryDefaults = %+v, %v", got, err)
			}
		}},
		{"delete device", http.MethodDelete, routeFixtureV10DevicesDevice1, true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.DeleteDevice(ctx, DeleteDeviceRequest{DeviceID: routeFixtureDevice1})
			if err != nil || !got.Result {
				t.Fatalf("DeleteDevice = %+v, %v", got, err)
			}
		}},
		{"rename device", http.MethodPut, routeFixtureV10DevicesDevice1, true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.UpdateDeviceName(ctx, UpdateDeviceNameRequest{DeviceID: routeFixtureDevice1, Name: "Desk lamp"})
			if err != nil || !got.Result {
				t.Fatalf("UpdateDeviceName = %+v, %v", got, err)
			}
		}},
		{"add device user", http.MethodPost, "/v1.0/devices/device-1/user", routeFixtureUser2, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.AddDeviceUser(ctx, AddDeviceUserRequest{DeviceID: routeFixtureDevice1, NickName: "Guest"})
			if err != nil || got.UserID != routeFixtureUser2 {
				t.Fatalf("AddDeviceUser = %+v, %v", got, err)
			}
		}},
		{"remove device user", http.MethodDelete, routeFixtureV10DevicesDevice1UsersUser2, true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.DeleteDeviceUser(ctx, DeleteDeviceUserRequest{DeviceID: routeFixtureDevice1, UserID: routeFixtureUser2})
			if err != nil || !got.Result {
				t.Fatalf("DeleteDeviceUser = %+v, %v", got, err)
			}
		}},
		{"list device users", http.MethodGet, "/v1.0/devices/device-1/users", []any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.ListDeviceUsers(ctx, ListDeviceUsersRequest{DeviceID: routeFixtureDevice1}); err != nil {
				t.Fatal(err)
			}
		}},
		{"device logs", http.MethodGet, "/v1.0/devices/device-1/logs", map[string]any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.QueryDeviceLogs(ctx, QueryDeviceLogsRequest{DeviceID: routeFixtureDevice1, Types: []string{"report"}}); err != nil {
				t.Fatal(err)
			}
		}},
		{"sub devices", http.MethodGet, "/v1.0/devices/device-1/sub-devices", []any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.QuerySubDevices(ctx, QuerySubDevicesRequest{DeviceID: routeFixtureDevice1}); err != nil {
				t.Fatal(err)
			}
		}},
		{"factory info", http.MethodGet, "/v1.0/devices/factory-infos", []any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.QueryDeviceFactoryInfos(ctx, QueryDeviceFactoryInfosRequest{DeviceIDs: []string{routeFixtureDevice1}}); err != nil {
				t.Fatal(err)
			}
		}},
		{"update device user", http.MethodPut, routeFixtureV10DevicesDevice1UsersUser2, true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.UpdateDeviceUser(ctx, UpdateDeviceUserRequest{DeviceID: routeFixtureDevice1, UserID: routeFixtureUser2, NickName: "Guest"})
			if err != nil || !got.Result {
				t.Fatalf("UpdateDeviceUser = %+v, %v", got, err)
			}
		}},
		{"get device user", http.MethodGet, routeFixtureV10DevicesDevice1UsersUser2, map[string]any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.GetDeviceUser(ctx, GetDeviceUserRequest{DeviceID: routeFixtureDevice1, UserID: routeFixtureUser2}); err != nil {
				t.Fatal(err)
			}
		}},
		{"rename outlet", http.MethodPut, "/v1.0/devices/device-1/multiple-name", true, func(t *testing.T, s *Session) {
			t.Helper()

			got, err := s.DevicesService.UpdateMultiOutletName(ctx, UpdateMultiOutletNameRequest{DeviceID: routeFixtureDevice1, Identifier: "outlet-1", Name: "Desk"})
			if err != nil || !got.Result {
				t.Fatalf("UpdateMultiOutletName = %+v, %v", got, err)
			}
		}},
		{"list outlets", http.MethodGet, "/v1.0/devices/device-1/multiple-names", []any{}, func(t *testing.T, s *Session) {
			t.Helper()

			if _, err := s.DevicesService.ListMultiOutletNames(ctx, ListMultiOutletNamesRequest{DeviceID: routeFixtureDevice1}); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			requests := 0

			server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
				requests++

				if request.Method != test.method || request.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", request.Method, request.URL.Path, test.method, test.path)
				}

				if request.Header.Get("X-Token") != routeFixtureSyntheticAccess || request.Header.Get("X-Requestid") == "" {
					t.Errorf("missing synthetic auth or request ID headers")
				}

				result := test.result
				if value, ok := result.(string); ok {
					quoted, _ := json.Marshal(value)
					result = encryptedJSON(quoted)
				}

				if plaintext, ok := result.(encryptedJSON); ok {
					// #nosec G401 -- synthetic response encryption mirrors Tuya's MD5 request key.
					secretHash := md5.Sum([]byte(request.Header.Get("X-Requestid") + syntheticRefreshFixture))
					secret := secretGenerating(request.Header.Get("X-Requestid"), "", hex.EncodeToString(secretHash[:]))

					encrypted, err := aesGCMEncrypt(string(plaintext), secret)
					if err != nil {
						t.Errorf("encrypt synthetic response: %v", err)

						return
					}

					result = string(encrypted)
				}

				_ = json.NewEncoder(responseWriter).Encode(map[string]any{"success": true, routeFixtureCode: 200, "result": result})
			}))
			defer server.Close()

			client, err := NewClient(WithCloudAPIURL(server.URL), WithHTTPClient(server.Client()))
			if err != nil {
				t.Fatal(err)
			}

			session := client.NewSession(Tokens{AccessToken: routeFixtureSyntheticAccess, RefreshToken: syntheticRefreshFixture})
			test.run(t, session)

			if requests != 1 {
				t.Fatalf("request count = %d, want 1", requests)
			}
		})
	}
}

func TestSyntheticDeviceDetailsProtocol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		onlineField string
		present     bool
		online      bool
		invalid     bool
	}{
		{"online", `,"online":true`, true, true, false},
		{"explicit-false", `,"online":false`, true, false, false},
		{"missing", "", false, false, false},
		{"null", `,"online":null`, false, false, true},
		{"string", `,"online":"true"`, false, false, true},
		{"number", `,"online":1`, false, false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			result := `[{"id":"device-1","status":[{"code":"switch","value":true}]` + test.onlineField + `},{"id":"device-2","online":false}]`

			server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
				assertDeviceDetailsQuery(t, request)
				writeSyntheticDetailsResponse(t, responseWriter, request, result)
			}))
			defer server.Close()

			client, err := NewClient(WithCloudAPIURL(server.URL), WithHTTPClient(server.Client()))
			if err != nil {
				t.Fatal(err)
			}

			session := client.NewSession(Tokens{AccessToken: routeFixtureSyntheticAccess, RefreshToken: syntheticRefreshFixture})
			response, err := session.DevicesService.QueryDevicesByIDs(context.Background(),
				QueryDevicesByIDsRequest{DeviceIDs: []string{routeFixtureDevice1, "device-2"}})

			if test.invalid {
				var classified *ClientError
				if !errors.As(err, &classified) || classified.Kind != ErrorProtocol {
					t.Fatalf("invalid online observation error = %v, want protocol failure", err)
				}

				return
			}

			if err != nil || len(response.Results) != 2 {
				t.Fatalf("device-details response = %+v, %v", response, err)
			}

			assertDeviceDetailsObservations(t, response.Results, test.present, test.online)
		})
	}
}

func writeSyntheticDetailsResponse(t *testing.T, responseWriter http.ResponseWriter, request *http.Request, result string) {
	t.Helper()

	secretHash := md5.Sum([]byte(request.Header.Get("X-Requestid") + syntheticRefreshFixture)) // #nosec G401 -- synthetic Tuya protocol key.
	secret := secretGenerating(request.Header.Get("X-Requestid"), "", hex.EncodeToString(secretHash[:]))

	encrypted, err := aesGCMEncrypt(result, secret)
	if err != nil {
		t.Errorf("encrypt device-details fixture: %v", err)

		return
	}

	err = json.NewEncoder(responseWriter).Encode(map[string]any{"success": true, "result": string(encrypted)})
	if err != nil {
		t.Errorf("write device-details fixture: %v", err)
	}
}

func assertDeviceDetailsObservations(t *testing.T, devices []Device, present, online bool) {
	t.Helper()

	first, second := devices[0], devices[1]
	if first.ID != routeFixtureDevice1 || first.OnlinePresent != present || first.Online != online {
		t.Fatalf("first device observation = %+v", first)
	}

	if second.ID != "device-2" || !second.OnlinePresent || second.Online {
		t.Fatalf("second device observation = %+v", second)
	}

	if len(first.Status) != 1 || first.Status[0].Code != "switch" || first.Status[0].Value != true {
		t.Fatalf("device status = %+v", first.Status)
	}
}

func assertDeviceDetailsQuery(t *testing.T, request *http.Request) {
	t.Helper()

	if request.Method != http.MethodGet || request.URL.Path != routeFixtureV10MLifeHaDevicesDetail {
		t.Errorf("device-details request = %s %s", request.Method, request.URL.Path)
	}

	if request.Header.Get("X-Token") != routeFixtureSyntheticAccess {
		t.Error("device-details request omitted account access token")
	}

	secretHash := md5.Sum([]byte(request.Header.Get("X-Requestid") + syntheticRefreshFixture)) // #nosec G401 -- synthetic Tuya protocol key.
	secret := secretGenerating(request.Header.Get("X-Requestid"), "", hex.EncodeToString(secretHash[:]))
	plaintext := decryptRequestPayload(t, request.URL.Query().Get("encdata"), secret)

	var query map[string]any

	if err := json.Unmarshal([]byte(plaintext), &query); err != nil {
		t.Errorf("decode device-details query: %v", err)

		return
	}

	if len(query) != 1 || query["devIds"] != "device-1,device-2" {
		t.Errorf("device-details query = %#v, want only devIds with both identifiers", query)
	}
}

// Synthetic HTTP acknowledgements exercise the real signed command path once.
func TestSendCommandsRequiresExplicitBooleanAcknowledgement(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, body string
		kind       ErrorKind
		code       string
		accepted   bool
	}{
		{"accepted", `{"success":true,"result":true}`, "", "", true},
		{"not-accepted", `{"success":true,"result":false}`, "", "", false},
		{"missing", `{"success":true,"msg":"credential-sentinel"}`, ErrorProtocol, "", false},
		{"null", `{"success":true,"result":null}`, ErrorProtocol, "", false},
		{"number", `{"success":true,"result":1}`, ErrorProtocol, "", false},
		{"object", `{"success":true,"result":{}}`, ErrorProtocol, "", false},
		{"array", `{"success":true,"result":[]}`, ErrorProtocol, "", false},
		{"malformed", `not-json-credential-sentinel`, ErrorProtocol, "", false},
		{"truncated", `{"success":true,"result":`, ErrorProtocol, "", false},
		{"permission", `{"success":false,"code":"1106","result":null}`, ErrorProvider, "1106", false},
		{"offline", `{"success":false,"code":"2001"}`, ErrorProvider, "2001", false},
		{"unauthorized", `{"success":false,"code":"1010"}`, ErrorUnauthorized, "1010", false},
	}
	for _, candidate := range cases {
		t.Run(candidate.name, func(t *testing.T) {
			t.Parallel()

			var requests atomic.Int32

			server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
				requests.Add(1)

				if request.Method != http.MethodPost || request.URL.Path != "/v1.1/m/thing/device-1/commands" ||
					request.Header.Get("X-Token") != routeFixtureSyntheticAccess || request.Header.Get("X-Sign") == "" {
					t.Error("command changed its signed method, target or account scope")
				}

				_, err := responseWriter.Write([]byte(candidate.body))
				if err != nil {
					t.Errorf("write synthetic acknowledgement: %v", err)
				}
			}))
			t.Cleanup(server.Close)

			client, err := NewClient(WithCloudAPIURL(server.URL), WithHTTPClient(server.Client()))
			if err != nil {
				t.Fatal(err)
			}

			session := client.NewSession(Tokens{AccessToken: routeFixtureSyntheticAccess, RefreshToken: syntheticRefreshFixture})

			result, err := session.DevicesService.SendCommands(context.Background(), SendCommandsRequest{
				DeviceID: routeFixtureDevice1, Commands: []Command{{Code: routeFixtureSwitch, Value: false}},
			})
			assertCommandAcknowledgement(t, result, err, candidate.kind, candidate.code, candidate.accepted)

			if requests.Load() != 1 {
				t.Fatalf("command exchanges = %d, want exactly one without retries", requests.Load())
			}
		})
	}
}

func assertCommandAcknowledgement(t *testing.T, result SendCommandsResponse, err error, kind ErrorKind, code string, accepted bool) {
	t.Helper()

	if kind == "" {
		if err != nil || result.Result != accepted {
			t.Fatalf("explicit acknowledgement = %+v, %v", result, err)
		}

		return
	}

	category := string(ErrorProvider)
	if kind == ErrorProtocol {
		category = string(ErrorProtocol)
	}

	assertSafeAPIFailure(t, err, kind, category, http.StatusOK, code)
}
