package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestResourceUsage(t *testing.T) {
	previous, err := parseResourceCPU([]byte("cpu  25 0 35 35 5 0 0 0 13 2\ncpu0 1 2 3\n"))
	if err != nil {
		t.Fatal(err)
	}
	current, err := parseResourceCPU([]byte("cpu  95 0 50 48 7 0 0 0 32 12\n"))
	if err != nil {
		t.Fatal(err)
	}
	if percent, ok := current.busySince(previous); !ok || percent != 85 {
		t.Fatalf("CPU usage = %v, %v, want 85, true", percent, ok)
	}
	if _, ok := current.busySince(resourceCPU{}); ok {
		t.Fatal("first CPU sample must establish a baseline")
	}
	if _, ok := previous.busySince(current); ok {
		t.Fatal("reset CPU counters must establish a new baseline")
	}
	if _, err := parseResourceCPU([]byte("cpu  95 x 50 48 7 0 0 0\n")); err == nil {
		t.Fatal("invalid CPU counters accepted")
	}

	percent, err := resourceMemoryPercent([]byte("MemTotal: 1000 kB\nMemFree: 10 kB\nMemAvailable: 200 kB\n"))
	if err != nil || percent != 80 {
		t.Fatalf("memory usage = %v, %v, want 80, nil", percent, err)
	}
	percent, err = resourceMemoryPercent([]byte("MemTotal: 1000 kB\nMemAvailable: 0 kB\n"))
	if err != nil || percent != 100 {
		t.Fatalf("memory with no available space = %v, %v, want 100, nil", percent, err)
	}
	if _, err := resourceMemoryPercent([]byte("MemTotal: 1000 kB\nMemFree: 10 kB\n")); err == nil {
		t.Fatal("missing available memory accepted")
	}

	disks, err := resourceDiskReadings([]byte(`Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/root    1100 810  190  81% /
/dev/root    1100 810  190  81% /
/dev/data     120  80   20  80% /var/lib/leqra data
/dev/logs     100 100   -1 102% /var/log
`))
	want := []resourceReading{{"Disk /", 81}, {"Disk /var/lib/leqra data", 80}, {"Disk /var/log", 100}}
	if err != nil || !reflect.DeepEqual(disks, want) {
		t.Fatalf("disk usage = %v, %v, want %v, nil", disks, err, want)
	}
	if _, err = resourceDiskReadings([]byte("unreadable filesystem")); err == nil {
		t.Fatal("missing filesystems accepted")
	}
}

func TestResourceAlertsNotifyOnceAndRetry(t *testing.T) {
	alerts := make(resourceAlerts)
	var messages []string
	notify := func(message string) error {
		messages = append(messages, message)
		return nil
	}
	check := func(readings ...resourceReading) {
		t.Helper()
		if err := alerts.check(readings, notify); err != nil {
			t.Fatal(err)
		}
	}
	check(resourceReading{"CPU", 80}, resourceReading{"Memory", 85}, resourceReading{"Disk /", 82})
	if len(messages) != 1 || !strings.Contains(messages[0], "Memory usage") ||
		!strings.Contains(messages[0], "Disk / usage") || strings.Contains(messages[0], "CPU") {
		t.Fatalf("threshold notification = %q", messages)
	}
	check(resourceReading{"Disk /", 85})
	check(resourceReading{"Memory", 89}, resourceReading{"Disk /", 90})
	if len(messages) != 1 {
		t.Fatalf("repeated or missing readings generated messages: %q", messages)
	}

	check(resourceReading{"Memory", 80})
	deliveryErr := errors.New("SMTP offline")
	attempts := 0
	memory := resourceReading{"Memory", 81}
	err := alerts.check([]resourceReading{memory}, func(string) error {
		attempts++
		return deliveryErr
	})
	if !errors.Is(err, deliveryErr) || attempts != 1 {
		t.Fatalf("failed delivery = %v after %d attempts", err, attempts)
	}
	check(memory, resourceReading{"Disk /", 85})
	check(memory)
	if len(messages) != 2 || !strings.Contains(messages[1], "Memory usage") ||
		strings.Contains(messages[1], "Disk") {
		t.Fatalf("retry did not notify precisely the rearmed resource: %q", messages)
	}
}
