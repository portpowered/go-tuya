package tuya

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/portpowered/go-tuya/pkg/tuya/internal/wire"
)

// AuthService is the service used to generate the QR code, and then validate the code to get the access token.
type AuthService service

// decodeAuthResponse reads an auth response into target. An envelope with
// success=false is the provider's rejection, returned as ErrorProvider joined
// with failure before target is decoded: Tuya sends some rejection codes as
// strings, which the typed envelope cannot hold, and a rejection must not be
// mistaken for a protocol error.
func decodeAuthResponse(ctx context.Context, response *http.Response, target any, failure error) ([]byte, error) {
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, transportFailure(ctx)
	}

	if response.StatusCode != http.StatusOK {
		return nil, responseStatusError(response.StatusCode, body)
	}

	var outcome struct {
		Success *bool `json:"success"`
	}

	if json.Unmarshal(body, &outcome) == nil && outcome.Success != nil && !*outcome.Success {
		return nil, clientError(ErrorProvider, errors.Join(failure, newAPIError("provider", response.StatusCode, body)))
	}

	err = json.Unmarshal(body, target)
	if err != nil {
		return nil, clientError(ErrorProtocol, newAPIError("protocol", response.StatusCode, body))
	}

	return body, nil
}

// RefreshToken refreshes the access token using the provided refresh token.
// Example output:
// "{\
// "t\":123123,\
// "sign\":\"1231\",
// \"tid\":\"1231\"
// ,\"success\":true,
// \"result\":\"1"}".
func (c *AuthService) RefreshToken(ctx context.Context, req RefreshTokenRequest) (RefreshTokenResponse, error) {
	// This is an explicit caller-requested exchange. Sign it with the supplied
	// refresh token and the session's current access token; do not refresh first.
	req.AuthorizationContext = &AuthorizationContext{
		AccessToken:  c.client.Tokens().AccessToken,
		RefreshToken: req.RefreshToken,
		ExpireTime:   0,
	}

	response, err := c.client.EncryptedClient.requestOperation(ctx, wire.OperationRefreshAccessToken(), []any{req.RefreshToken}, nil, nil, &req)
	if err != nil {
		return RefreshTokenResponse{}, fmt.Errorf("failed to refresh token: %w", err)
	}

	wireResponse, err := decodeWireResponse[wire.RefreshTokenEnvelope](response)
	if err != nil {
		return RefreshTokenResponse{}, clientError(ErrorProtocol, fmt.Errorf("failed to decode refresh response: %w", err))
	}

	if dereference(wireResponse.Success) && wireResponse.Result != nil {
		timestamp := dereference(wireResponse.T)
		expirySeconds := dereference(wireResponse.Result.ExpireTime)

		return RefreshTokenResponse{
			AccessToken:  dereference(wireResponse.Result.AccessToken),
			RefreshToken: dereference(wireResponse.Result.RefreshToken),
			// The refresh endpoint returns expireTime as a duration in seconds.
			// The public RefreshTokenResponse has historically exposed its
			// expiry as an epoch timestamp in milliseconds.
			ExpireTime: timestamp + expirySeconds*1000,
			UID:        dereference(wireResponse.Result.Uid),
			T:          timestamp,
		}, nil
	}

	return RefreshTokenResponse{}, clientError(ErrorProvider, errors.Join(errRefreshTokenFailure, newAPIError("provider", response.StatusCode, nil)))
}

// RefreshTokenRequest represents a request to refresh an access token.
type RefreshTokenRequest struct {
	Request

	RefreshToken string `json:"refresh_token"`
}

// GetRequest returns the underlying Request for the RefreshTokenRequest.
func (r *RefreshTokenRequest) GetRequest() Request {
	return r.Request
}

// RefreshTokenResponse represents the response from a token refresh request.
type RefreshTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	// Time of expiry in time since epoch format.
	ExpireTime int64  `json:"expire_time"`
	UID        string `json:"uid"`
	T          int64  `json:"t"`
}

// GenerateQrCodeForLogin generates a QR code for login authentication.
func (c *AuthService) GenerateQrCodeForLogin(ctx context.Context, req LoginRequest) (LoginResponse, error) {
	schema := req.Schema
	if schema == "" {
		schema = AuthenticationSchema
	}

	query, err := wireQueryValues(wire.GenerateLoginQRCodeParams{
		Clientid: c.client.ClientID,
		Usercode: req.AccessCode,
		Schema:   schema,
	})
	if err != nil {
		return LoginResponse{}, clientError(ErrorProtocol, err)
	}

	endpoint := c.client.AuthenticationURL + wire.RouteGenerateLoginQRCode + "?" + query.Encode()

	httpRequest, err := http.NewRequestWithContext(ctx, wire.MethodGenerateLoginQRCode, endpoint, nil)
	if err != nil {
		return LoginResponse{}, clientError(ErrorInvalidOperation, err)
	}

	httpRequest.Header.Set("Content-Type", "application/json")

	response, err := c.client.HTTPClient.Do(httpRequest)
	if err != nil {
		return LoginResponse{}, transportFailure(ctx)
	}

	defer func() {
		_ = response.Body.Close()
	}()

	var loginResponse wire.QRCodeEnvelope

	responseBody, err := decodeAuthResponse(ctx, response, &loginResponse, errLoginFailure)
	if err != nil {
		return LoginResponse{}, err
	}

	// decodeAuthResponse already returned an explicit success=false rejection, so
	// an envelope that still lacks success=true is malformed.
	if !dereference(loginResponse.Success) {
		return LoginResponse{}, clientError(ErrorProtocol, errors.Join(errLoginFailure, newAPIError("protocol", response.StatusCode, responseBody)))
	}

	var qrCode string
	if loginResponse.Result != nil {
		qrCode = dereference(loginResponse.Result.Qrcode)
	}

	// Possible response:
	// Failed due to wrong URI: "{\"code\":\"-9999999\",\"msg\":\"app param is invalid\",\"t\":123,\"tid\":\"123\",\"success\":false}"
	// Success: {"success":true,"tid":"123","t":123,"result":{"qrcode":"123"}}
	// "https://openapi.tuyaus.com/v1.0/m/life/home-assistant/qrcode/tokens?clientid=123&usercode=12312&schema=haauthorize"
	// The QRlogin has to be prefixed with: f"tuyaSmart--qrLogin?token=
	// See: https://github.com/home-assistant/core/blob/dev/homeassistant/components/tuya/config_flow.py#L48
	return LoginResponse{
		Code:            qrCode,
		QrFormattedCode: "tuyaSmart--qrLogin?token=" + qrCode,
	}, nil
}

// ValidateLoginCode validates the login code and returns the access token.
// Input example:
// curl -X GET https://apigw.iotbing.com/v1.0/m/life/home-assistant/qrcode/tokens/code?clientid=12312312&usercode=12312
// Output example:
// {"success":true,"tid":"12312","t":123123,
// "result":{"access_token":"1231","refresh_token":"123123","expire_time":7200,
// "terminal_id":"1231231","uid":"1231","username":"123123","endpoint":"https://apigw.tuyaus.com"}}
func (c *AuthService) ValidateLoginCode(ctx context.Context, req ValidateLoginCodeRequest) (ValidateLoginCodeResponse, error) {
	query, err := wireQueryValues(wire.ValidateLoginCodeParams{
		Clientid: c.client.ClientID,
		Usercode: req.UserCode,
	})
	if err != nil {
		return ValidateLoginCodeResponse{}, clientError(ErrorProtocol, err)
	}

	path := fmt.Sprintf(wire.RouteValidateLoginCode, url.PathEscape(req.LoginCode))
	endpoint := c.client.AuthenticationURL + path + "?" + query.Encode()

	httpRequest, err := http.NewRequestWithContext(ctx, wire.MethodValidateLoginCode, endpoint, nil)
	if err != nil {
		return ValidateLoginCodeResponse{}, clientError(ErrorInvalidOperation, err)
	}

	httpRequest.Header.Set("Content-Type", "application/json")

	response, err := c.client.HTTPClient.Do(httpRequest)
	if err != nil {
		return ValidateLoginCodeResponse{}, transportFailure(ctx)
	}

	defer func() {
		_ = response.Body.Close()
	}()

	var validateLoginCodeResponse wire.LoginCodeEnvelope

	responseBody, err := decodeAuthResponse(ctx, response, &validateLoginCodeResponse, errLoginCodeValidationFailure)
	if err != nil {
		return ValidateLoginCodeResponse{}, err
	}

	// decodeAuthResponse already returned an explicit success=false rejection, so
	// an envelope without success=true and a result is malformed.
	if !dereference(validateLoginCodeResponse.Success) || validateLoginCodeResponse.Result == nil {
		diagnostic := newAPIError("protocol", response.StatusCode, responseBody)

		return ValidateLoginCodeResponse{}, clientError(ErrorProtocol, errors.Join(errLoginCodeValidationFailure, diagnostic))
	}

	return ValidateLoginCodeResponse{
		Success:      dereference(validateLoginCodeResponse.Success),
		AccessToken:  dereference(validateLoginCodeResponse.Result.AccessToken),
		RefreshToken: dereference(validateLoginCodeResponse.Result.RefreshToken),
		ExpireTime:   dereference(validateLoginCodeResponse.Result.ExpireTime),
		TerminalID:   dereference(validateLoginCodeResponse.Result.TerminalId),
		UID:          dereference(validateLoginCodeResponse.Result.Uid),
		Username:     dereference(validateLoginCodeResponse.Result.Username),
		Endpoint:     dereference(validateLoginCodeResponse.Result.Endpoint),
	}, nil
}
