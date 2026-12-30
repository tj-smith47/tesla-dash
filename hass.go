package main

import (
	"cmp"
	"encoding/json"
	"os"
	"strings"
)

// hassEntity is one reading offered to Home Assistant. Kind is the Home
// Assistant platform; Unit, Class and State are its unit_of_measurement,
// device_class and state_class.
type hassEntity struct {
	Field, Name, Kind, Unit, Class, State, Template string
}

// strip is the template for a reading that carries its type's name in front
// of the value, such as "ShiftStateP".
func strip(prefix string) string {
	return "{{ (value_json or 'None') | replace('" + prefix + "', '') }}"
}

// hassEntities are the readings Home Assistant is told about. The states
// are the car's own telemetry topics, so nothing is published twice.
var hassEntities = []hassEntity{
	{Field: "BatteryLevel", Name: "Battery", Kind: "sensor", Unit: "%", Class: "battery", State: "measurement"},
	{Field: "ChargeLimitSoc", Name: "Charge limit", Kind: "sensor", Unit: "%", State: "measurement"},
	{Field: "RatedRange", Name: "Range", Kind: "sensor", Unit: "mi", Class: "distance", State: "measurement"},
	{Field: "Odometer", Name: "Odometer", Kind: "sensor", Unit: "mi", Class: "distance", State: "total_increasing"},
	{Field: "VehicleSpeed", Name: "Speed", Kind: "sensor", Unit: "mph", Class: "speed", State: "measurement"},
	{Field: "InsideTemp", Name: "Cabin temperature", Kind: "sensor", Unit: "°C", Class: "temperature", State: "measurement"},
	{Field: "OutsideTemp", Name: "Outside temperature", Kind: "sensor", Unit: "°C", Class: "temperature", State: "measurement"},
	{Field: "ACChargingPower", Name: "Charging power", Kind: "sensor", Unit: "kW", Class: "power", State: "measurement"},
	{Field: "TpmsPressureFl", Name: "Tire pressure front left", Kind: "sensor", Unit: "bar", Class: "pressure", State: "measurement"},
	{Field: "TpmsPressureFr", Name: "Tire pressure front right", Kind: "sensor", Unit: "bar", Class: "pressure", State: "measurement"},
	{Field: "TpmsPressureRl", Name: "Tire pressure rear left", Kind: "sensor", Unit: "bar", Class: "pressure", State: "measurement"},
	{Field: "TpmsPressureRr", Name: "Tire pressure rear right", Kind: "sensor", Unit: "bar", Class: "pressure", State: "measurement"},
	{Field: "Gear", Name: "Gear", Kind: "sensor", Template: strip("ShiftState")},
	{Field: "DetailedChargeState", Name: "Charging", Kind: "sensor", Template: strip("DetailedChargeState")},
	{Field: "SentryMode", Name: "Sentry", Kind: "sensor", Template: strip("SentryModeState")},
	{Field: "Version", Name: "Software", Kind: "sensor"},
	// Home Assistant's lock class reads "on" as unlocked.
	{Field: "Locked", Name: "Doors", Kind: "binary_sensor", Class: "lock", Template: "{{ 'OFF' if value_json else 'ON' }}"},
	{Field: "ChargePortDoorOpen", Name: "Charge port", Kind: "binary_sensor", Class: "door", Template: "{{ 'ON' if value_json else 'OFF' }}"},
	{Field: "Location", Name: "Location", Kind: "device_tracker"},
}

// hassDiscovery returns the retained messages, by topic, that make one car
// appear in Home Assistant as a device, using MQTT discovery.
func hassDiscovery(vin, name, model string) map[string][]byte {
	id := "tesla_dash_" + strings.ToLower(vin)
	if name == "" {
		name = "Tesla"
	}
	device := map[string]any{"identifiers": []string{id}, "name": name, "manufacturer": "Tesla", "model": model}
	out := map[string][]byte{}
	// Home Assistant can be set to listen under another prefix.
	prefix := cmp.Or(os.Getenv("HASS_DISCOVERY_PREFIX"), "homeassistant")
	for _, e := range hassEntities {
		topic := "telemetry/" + vin + "/v/" + e.Field
		config := map[string]any{"name": e.Name, "unique_id": id + "_" + strings.ToLower(e.Field), "device": device}
		if e.Kind == "device_tracker" {
			config["json_attributes_topic"] = topic
			config["json_attributes_template"] = "{{ {'latitude': value_json.latitude, 'longitude': value_json.longitude} | tojson }}"
			config["source_type"] = "gps"
		} else {
			config["state_topic"] = topic
			// A reading the car has dropped arrives as null, which Home
			// Assistant shows as unknown when it is passed on as None.
			config["value_template"] = cmp.Or(e.Template, "{{ value_json }}")
		}
		for key, value := range map[string]string{"unit_of_measurement": e.Unit, "device_class": e.Class, "state_class": e.State} {
			if value != "" {
				config[key] = value
			}
		}
		payload, _ := json.Marshal(config)
		out[prefix+"/"+e.Kind+"/"+id+"/"+strings.ToLower(e.Field)+"/config"] = payload
	}
	return out
}
