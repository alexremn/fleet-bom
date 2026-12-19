// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
)

func TestNameAndVersionOfAChartReference(t *testing.T) {
	for ref, want := range map[string][2]string{
		"redis":                                  {"redis", ""},
		"./charts/redis":                         {"redis", ""},
		"oci://registry.example.com/x/redis/":    {"redis", ""},
		"https://c.example.com/redis-17.0.0.tgz": {"redis", "17.0.0"},
		"./kube-state-metrics-5.1.0-rc.1.tgz":    {"kube-state-metrics", "5.1.0-rc.1"},
		"https://u:p@c.example.com/redis-17.0.0+b1.tgz?token=a/b#c": {"redis", "17.0.0+b1"},
		"redis.tgz":    {"redis", ""},
		"redis-17.0.0": {"redis-17.0.0", ""},
		"./":           {"", ""},
		"..":           {"", ""},
		".":            {"", ""},
		"":             {"", ""},
	} {
		if name, ver := model.ChartName(ref); name != want[0] || ver != want[1] {
			t.Errorf("ChartName(%q) = %q, %q, want %q", ref, name, ver, want)
		}
	}
}
