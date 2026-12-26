package tuya

import (
	"context"
	"errors"
	"math"
	"strconv"

	wire "github.com/portpowered/go-tuya/pkg/dependencymodels"
)

var errRoomWithoutIdentifier = errors.New("room has no usable identifier")

// maximumExactInteger is the largest integer up to which every integer has its own float64.
const maximumExactInteger = 1<<53 - 1

// HomeService provides methods for managing smart homes.
type HomeService service

// QueryHomes retrieves all homes for the authenticated user.
func (h *HomeService) QueryHomes(ctx context.Context, req QueryHomesRequest) (QueryHomesResponse, error) {
	resp, err := h.client.EncryptedClient.requestOperation(ctx, wire.OperationQueryHomes(), nil, nil, nil, &req)
	if err != nil {
		return QueryHomesResponse{}, err
	}

	wireResponse, err := decodeWireResponse[wire.HomeListEnvelope](resp)
	if err != nil {
		return QueryHomesResponse{}, err
	}

	var wireHomes []wire.HomeRecord
	if wireResponse.Result != nil {
		wireHomes = *wireResponse.Result
	}

	homes := mapWireHomes(wireHomes)

	return QueryHomesResponse{
		Results: homes,
		Success: false,
		Message: "",
	}, nil
}

// QueryDeviceRoom returns the room that a device is in. A device in no room has a nil Room.
// Tuya has no call that lists the rooms of a home, so their devices are asked one by one.
func (h *HomeService) QueryDeviceRoom(ctx context.Context, req QueryDeviceRoomRequest) (QueryDeviceRoomResponse, error) {
	resp, err := h.client.EncryptedClient.requestOperation(ctx, wire.OperationQueryDeviceRoom(), []any{req.DeviceID}, nil, nil, &req)
	if err != nil {
		return QueryDeviceRoomResponse{}, err
	}

	if resp.Body[wire.PropertyDeviceRoomEnvelopeResult] == "" {
		return QueryDeviceRoomResponse{Room: nil}, nil
	}

	wireResponse, err := decodeWireResponse[wire.DeviceRoomEnvelope](resp)
	if err != nil {
		return QueryDeviceRoomResponse{}, err
	}

	room := wireResponse.Result
	if room == nil || (room.Id == nil && room.Name == nil && room.DisplayOrder == nil && len(room.AdditionalProperties) == 0) {
		return QueryDeviceRoomResponse{Room: nil}, nil
	}

	roomID, err := roomIdentifier(room.Id)
	if err != nil {
		return QueryDeviceRoomResponse{}, err
	}

	return QueryDeviceRoomResponse{Room: &Room{
		ID:           roomID,
		Name:         dereference(room.Name),
		DisplayOrder: dereference(room.DisplayOrder),
	}}, nil
}

// roomIdentifier accepts a room identifier as text or as a number. A number that the JSON decoder
// has rounded would name another room, so it is refused.
func roomIdentifier(value any) (string, error) {
	switch identifier := value.(type) {
	case string:
		if identifier != "" {
			return identifier, nil
		}
	case float64:
		if identifier != math.Trunc(identifier) || math.Abs(identifier) > maximumExactInteger {
			break
		}

		return strconv.FormatFloat(identifier, 'f', -1, 64), nil
	}

	return "", clientError(ErrorProtocol, errRoomWithoutIdentifier)
}

func mapWireHomes(records []wire.HomeRecord) []Home {
	homes := make([]Home, len(records))
	for i, home := range records {
		homes[i] = Home{
			// The home id is the owner id. Confusing.
			ID:         dereference(home.OwnerId),
			Name:       dereference(home.Name),
			GeoName:    dereference(home.GeoName),
			TimeZone:   "",
			CreateTime: 0,
			UpdateTime: 0,
		}
	}

	return homes
}
