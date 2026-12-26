package tuya_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/portpowered/go-tuya/pkg/tuya"
)

const productsDirectory = "testdata/products"

//nolint:gochecknoglobals // Test flags are registered before the tests run.
var updateGolden = flag.Bool("update", false, "write the golden files from the current conversions")

// product is one sample. State uses the wire form of a device status.
type product struct {
	Category string                    `json:"category"`
	State    []tuya.DeviceStatusChange `json:"state"`
}

type convertedProduct struct {
	Capabilities []convertedCapability `json:"capabilities"`
	Error        string                `json:"error,omitempty"`
	Commands     []convertedCommand    `json:"commands"`
}

type convertedCapability struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

type convertedCommand struct {
	Type  string `json:"type"`
	Code  string `json:"code"`
	Value any    `json:"value"`
}

// requestedCapabilities are the values each sample is asked to command.
func requestedCapabilities() []tuya.Capability {
	return []tuya.Capability{
		&tuya.PowerCapability{State: tuya.PowerStateOn},
		&tuya.PowerCapability{State: tuya.PowerStateOff},
		&tuya.BrightnessCapability{Level: 40},
		&tuya.ColorCapability{Hue: 120, Saturation: 50, Value: 80},
		&tuya.ColorTemperatureCapability{Mireds: 250},
		&tuya.FanSpeedCapability{Speed: 50},
		&tuya.LockCapability{State: tuya.LockStateLocked},
		&tuya.WindowCoveringCapability{Position: 25},
	}
}

func TestProductsMatchTheirGoldenFiles(t *testing.T) {
	t.Parallel()

	samples, err := filepath.Glob(filepath.Join(productsDirectory, "samples", "*.json"))
	if err != nil || len(samples) == 0 {
		t.Fatalf("samples = %d, error %v", len(samples), err)
	}

	for _, sample := range samples {
		t.Run(filepath.Base(sample), func(t *testing.T) {
			t.Parallel()
			compareWithGolden(t, sample)
		})
	}
}

// Every supported category needs a sample, except those the source has none of.
func TestSupportedCategoriesHaveSamples(t *testing.T) {
	t.Parallel()

	withoutSample := []string{"fwd", "ipc", "ms", "tgkg", "tgq"}

	for _, category := range tuya.NewDeviceCapabilityMap().GetSupportedCategories() {
		samples, err := filepath.Glob(filepath.Join(productsDirectory, "samples", category+"_*.json"))
		if err != nil {
			t.Fatal(err)
		}

		if len(samples) == 0 && !slices.Contains(withoutSample, category) {
			t.Errorf("category %s has no sample product", category)
		}
	}
}

func compareWithGolden(t *testing.T, sample string) {
	t.Helper()

	content, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}

	var described product

	err = json.Unmarshal(content, &described)
	if err != nil {
		t.Fatal(err)
	}

	got, err := json.MarshalIndent(convert(described), "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	got = append(got, '\n')
	golden := filepath.Join(productsDirectory, "golden", filepath.Base(sample))

	if *updateGolden {
		err = os.WriteFile(golden, got, 0o600)
		if err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden file; run with -update and review it: %v", err)
	}

	if !bytes.Equal(got, want) {
		t.Errorf("%s changed; run with -update and review the difference.\ngot:\n%s\nwant:\n%s", golden, got, want)
	}
}

func convert(described product) convertedProduct {
	capabilities := tuya.NewDeviceCapabilityMap()
	result := convertedProduct{Capabilities: []convertedCapability{}, Error: "", Commands: []convertedCommand{}}

	read, err := capabilities.GetCapabilitiesFromTuyaStatus(described.Category, described.State)
	if err != nil {
		result.Error = err.Error()
	}

	for _, capability := range read {
		result.Capabilities = append(result.Capabilities, convertedCapability{
			Type: capability.GetCapabilityType(), Value: capability.GetValue(),
		})
	}

	for _, requested := range requestedCapabilities() {
		code, value, err := capabilities.GetTuyaCommandFromCapability(described.Category, requested)
		if err != nil {
			// The category does not support this capability, so nothing is sent.
			continue
		}

		result.Commands = append(result.Commands, convertedCommand{
			Type: requested.GetCapabilityType(), Code: code, Value: value,
		})
	}

	return result
}
