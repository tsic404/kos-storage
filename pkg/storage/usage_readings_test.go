package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
)

// usageSource serves the sampled fill a case configures.
type usageSource struct {
	samples []VolumeUsage
	err     error
}

// Usage implements UsageSource.
func (s usageSource) Usage(context.Context) ([]VolumeUsage, error) {
	return s.samples, s.err
}

// TestUsage__WithoutAMetricSourceStatesItIsUnmeasurable requires the usage item
// to say that no metric source is configured instead of showing allocated
// capacity as usage (STORAGE-C-1, STORAGE-C-83).
func TestUsage__WithoutAMetricSourceStatesItIsUnmeasurable(t *testing.T) {
	value := valueOf(t, readingsAt(newCluster(t)), owner, ItemUsage).(map[string]any)
	if value["available"] != false {
		t.Fatalf("usage = %v, want an unmeasurable answer", value)
	}
	if reason, _ := value["reason"].(string); strings.TrimSpace(reason) == "" {
		t.Fatalf("usage = %v, want the reason it is unmeasurable", value)
	}
	if _, presentsSamples := value["volumes"]; presentsSamples {
		t.Fatalf("usage = %v, want no sample presented as usage", value)
	}
}

// TestUsage__MetricFailureKeepsTheItemAndStatesTheReason requires a failing
// metric source to keep the item and carry the reason, not to fail the page
// (STORAGE-C-1).
func TestUsage__MetricFailureKeepsTheItemAndStatesTheReason(t *testing.T) {
	readings := readingsAt(newCluster(t))
	readings.Usage = usageSource{err: errors.New("sample refused")}

	value := valueOf(t, readings, owner, ItemUsage).(map[string]any)
	if value["available"] != false {
		t.Fatalf("usage = %v, want an unmeasurable answer after a failed read", value)
	}
	if reason, _ := value["reason"].(string); !strings.Contains(reason, "sample refused") {
		t.Fatalf("usage reason = %q, want the metric failure it observed", reason)
	}
}

// TestUsage__SamplesAreServedWhenTheSourceIsConfigured requires the item to
// serve the sampled fill once a metric source exists (STORAGE-C-1).
func TestUsage__SamplesAreServedWhenTheSourceIsConfigured(t *testing.T) {
	readings := readingsAt(newCluster(t))
	readings.Usage = usageSource{samples: []VolumeUsage{{Namespace: "data", Name: "data", Used: "1Gi", Capacity: "10Gi"}}}

	value := valueOf(t, readings, owner, ItemUsage).(map[string]any)
	if value["available"] != true {
		t.Fatalf("usage = %v, want the item available", value)
	}
	samples, ok := value["volumes"].([]VolumeUsage)
	if !ok || len(samples) != 1 || samples[0].Name != "data" || samples[0].Used != "1Gi" {
		t.Fatalf("usage samples = %v, want the configured sample", value["volumes"])
	}
}

// TestReadings__UnknownItemIsACapabilityFailure requires an item this product
// does not declare to answer with the capability-missing failure instead of an
// empty value (KOSD-C-53).
func TestReadings__UnknownItemIsACapabilityFailure(t *testing.T) {
	failure := failureOf(t, readingsAt(newCluster(t)), owner, "no-such-item")
	if failure.Code != controlplane.CodeCapabilityMissing {
		t.Fatalf("failure code = %q, want %q", failure.Code, controlplane.CodeCapabilityMissing)
	}
	if _, err := readingsAt(newCluster(t)).Read(context.Background(), owner, extension.PageItem{ID: "no-such-item"}); err == nil {
		t.Fatal("the page read of an undeclared item succeeded")
	}
}

// TestReadings__ObservedAtIsTheReadClock requires every item value to carry the
// moment the read observed it (KOSD-C-13).
func TestReadings__ObservedAtIsTheReadClock(t *testing.T) {
	reading, failure := readingsAt(newCluster(t)).Read(context.Background(), owner, extension.PageItem{ID: ItemUsage})
	if failure != nil {
		t.Fatalf("read the usage item: %s", failure.Message)
	}
	if !reading.ObservedAt.Equal(clock) {
		t.Fatalf("observedAt = %s, want the read clock %s", reading.ObservedAt, clock)
	}
	if _, known := reading.Value.(map[string]any); !known {
		t.Fatalf("usage value = %T, want the item object", reading.Value)
	}
}
