package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const resourceAlertThreshold = 80

type resourceReading struct {
	name    string
	percent float64
}

type resourceAlerts map[string]bool

// Check each resource independently. A failed or missing reading cannot rearm an
// alert, and a failed delivery leaves the excursion eligible for the next poll.
func (alerts resourceAlerts) check(readings []resourceReading, notify func(string) error) error {
	var high []resourceReading
	var body strings.Builder
	for _, reading := range readings {
		if reading.percent <= resourceAlertThreshold {
			delete(alerts, reading.name)
		} else if !alerts[reading.name] {
			high = append(high, reading)
			fmt.Fprintf(&body, "%s usage is %.2f%% (threshold %d%%).\r\n", reading.name, reading.percent, resourceAlertThreshold)
		}
	}
	if len(high) == 0 {
		return nil
	}
	if err := notify(body.String()); err != nil {
		return err
	}
	for _, reading := range high {
		alerts[reading.name] = true
	}
	return nil
}

func monitorResources(ctx context.Context, dataPath string, mail func(context.Context, string, string) error) {
	host, err := os.Hostname()
	if err != nil {
		host = "leqra server"
	}
	// Probe the database's mounted filesystem as well as root, where system
	// services and logs can fill a separate filesystem.
	dataPath, err = filepath.Abs(dataPath)
	if err != nil {
		log.Printf("resource monitor data path: %v", err)
		return
	}
	var previous resourceCPU
	alerts := make(resourceAlerts)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		readings, err := sampleResources(ctx, dataPath, &previous)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("resource monitor: %v", err)
		}
		err = alerts.check(readings, func(body string) error {
			log.Printf("resource alert: %s", strings.TrimSpace(body))
			if mail == nil {
				return nil
			}
			return mail(ctx, fmt.Sprintf("[leqra] %s resource usage above %d%%", host, resourceAlertThreshold),
				fmt.Sprintf("Host: %s\r\nChecked: %s\r\n\r\n%s", host, time.Now().UTC().Format(time.RFC3339), body))
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("resource alert delivery failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sampleResources(ctx context.Context, dataPath string, previous *resourceCPU) ([]resourceReading, error) {
	var readings []resourceReading
	var errs []error
	cpuData, err := os.ReadFile("/proc/stat")
	if err == nil {
		var current resourceCPU
		current, err = parseResourceCPU(cpuData)
		if err == nil {
			if percent, ok := current.busySince(*previous); ok {
				readings = append(readings, resourceReading{"CPU", percent})
			}
			*previous = current
		}
	}
	if err != nil {
		errs = append(errs, fmt.Errorf("CPU: %w", err))
	}
	memData, err := os.ReadFile("/proc/meminfo")
	if err == nil {
		var percent float64
		percent, err = resourceMemoryPercent(memData)
		if err == nil {
			readings = append(readings, resourceReading{"Memory", percent})
		}
	}
	if err != nil {
		errs = append(errs, fmt.Errorf("memory: %w", err))
	}
	diskCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	df := exec.CommandContext(diskCtx, "df", "-Pk", "/", dataPath)
	df.Env = append(os.Environ(), "LC_ALL=C")
	diskData, err := df.Output()
	// df can still report a valid filesystem when another operand fails.
	disks, diskErr := resourceDiskReadings(diskData)
	readings = append(readings, disks...)
	if err != nil || diskErr != nil {
		errs = append(errs, fmt.Errorf("disk: %w", errors.Join(err, diskErr)))
	}
	return readings, errors.Join(errs...)
}

type resourceCPU struct {
	total, idle uint64
}

func parseResourceCPU(data []byte) (resourceCPU, error) {
	line, _, _ := strings.Cut(string(data), "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return resourceCPU{}, errors.New("missing aggregate CPU counters")
	}
	var cpu resourceCPU
	// user, nice, system, idle, iowait, irq, softirq, steal. Guest time is
	// already included in user and nice.
	for i, value := range fields[1:9] {
		counter, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return resourceCPU{}, fmt.Errorf("invalid CPU counter: %w", err)
		}
		cpu.total += counter
		if i == 3 || i == 4 {
			cpu.idle += counter
		}
	}
	return cpu, nil
}

func (current resourceCPU) busySince(previous resourceCPU) (float64, bool) {
	if previous.total == 0 || current.total <= previous.total || current.idle < previous.idle {
		return 0, false
	}
	total, idle := current.total-previous.total, current.idle-previous.idle
	if idle > total {
		return 0, false
	}
	return 100 * float64(total-idle) / float64(total), true
}

func resourceMemoryPercent(data []byte) (float64, error) {
	var total, available uint64
	var hasAvailable bool
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || (fields[0] != "MemTotal:" && fields[0] != "MemAvailable:") {
			continue
		}
		value, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, err
		}
		if fields[0] == "MemTotal:" {
			total = value
		} else {
			available, hasAvailable = value, true
		}
	}
	if total == 0 || !hasAvailable || available > total {
		return 0, errors.New("missing or invalid MemTotal/MemAvailable")
	}
	return 100 * float64(total-available) / float64(total), nil
}

var resourceDiskLine = regexp.MustCompile(`(?m)^.+?[\t ]+[0-9]+[\t ]+([0-9]+)[\t ]+(-?[0-9]+)[\t ]+[0-9]+%[\t ]+(.+)$`)

func resourceDiskReadings(data []byte) ([]resourceReading, error) {
	var readings []resourceReading
	seen := make(map[string]bool)
	for _, row := range resourceDiskLine.FindAllStringSubmatch(string(data), -1) {
		used, usedErr := strconv.ParseUint(row[1], 10, 64)
		available, availErr := strconv.ParseInt(row[2], 10, 64)
		mount := row[3]
		if usedErr != nil || availErr != nil || (used == 0 && available <= 0) || seen[mount] {
			continue
		}
		// Match df's used capacity denominator, which excludes blocks
		// reserved by the filesystem from the space available to leqra.
		percent := 100 * float64(used) / (float64(used) + float64(max(0, available)))
		readings = append(readings, resourceReading{"Disk " + mount, percent})
		seen[mount] = true
	}
	if len(readings) == 0 {
		return nil, errors.New("df returned no filesystem readings")
	}
	return readings, nil
}
