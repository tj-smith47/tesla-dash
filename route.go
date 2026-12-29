package main

import (
	"encoding/base64"
	"encoding/binary"
)

// routeLine decodes the car's planned route: base64 of a protobuf message
// whose first field is an encoded polyline with six decimal places. Anything
// that does not parse gives no route.
func routeLine(encoded string) [][2]float64 {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) < 2 || raw[0] != 0x0a {
		return nil
	}
	n, used := binary.Uvarint(raw[1:])
	if used <= 0 || uint64(len(raw)-1-used) < n {
		return nil
	}
	line := raw[1+used : 1+used+int(n)]
	var out [][2]float64
	var at [2]int
	for i := 0; i < len(line); {
		for axis := range 2 {
			var value, shift uint
			for {
				if i >= len(line) || line[i] < 63 {
					return out
				}
				c := uint(line[i] - 63)
				i++
				value |= (c & 0x1f) << shift
				shift += 5
				if c < 0x20 {
					break
				}
			}
			delta := int(value >> 1)
			if value&1 == 1 {
				delta = ^delta
			}
			at[axis] += delta
		}
		out = append(out, [2]float64{float64(at[0]) / 1e6, float64(at[1]) / 1e6})
	}
	return out
}

// ahead drops the part of a route the car has already driven: everything
// before the point nearest to it.
func ahead(route [][2]float64, lat, lon float64) [][2]float64 {
	if len(route) == 0 {
		return nil
	}
	nearest, best := 0, meters(lat, lon, route[0][0], route[0][1])
	for i, p := range route {
		if m := meters(lat, lon, p[0], p[1]); m < best {
			nearest, best = i, m
		}
	}
	return append([][2]float64{{lat, lon}}, route[nearest+1:]...)
}
