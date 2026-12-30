package main

import (
	"encoding/json"
	"testing"
)

func TestHassDiscovery(t *testing.T) {
	msgs := hassDiscovery("VIN123", "Rosie", "Model Y")
	if len(msgs) != len(hassEntities) {
		t.Fatalf("%d messages for %d entities", len(msgs), len(hassEntities))
	}
	var battery map[string]any
	if err := json.Unmarshal(msgs["homeassistant/sensor/tesla_dash_vin123/batterylevel/config"], &battery); err != nil {
		t.Fatal(err)
	}
	if battery["state_topic"] != "telemetry/VIN123/v/BatteryLevel" || battery["device_class"] != "battery" || battery["unique_id"] != "tesla_dash_vin123_batterylevel" {
		t.Errorf("battery: %v", battery)
	}
	if battery["device"].(map[string]any)["name"] != "Rosie" {
		t.Errorf("device: %v", battery["device"])
	}
	var where map[string]any
	_ = json.Unmarshal(msgs["homeassistant/device_tracker/tesla_dash_vin123/location/config"], &where)
	if where["json_attributes_topic"] != "telemetry/VIN123/v/Location" || where["state_topic"] != nil {
		t.Errorf("tracker: %v", where)
	}
}
