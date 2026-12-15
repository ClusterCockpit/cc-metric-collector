// Copyright (C) NHR@FAU, University Erlangen-Nuremberg.
// All rights reserved. This file is part of cc-lib.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.
// additional authors:
// Holger Obermaier (NHR@KIT)

package collectors

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"sync"

	cclog "github.com/ClusterCockpit/cc-lib/v2/ccLogger"
	lp "github.com/ClusterCockpit/cc-lib/v2/ccMessage"
)

const CUSTOMCMDPATH = `/home/unrz139/Work/cc-metric-collector/collectors/custom`

type CustomCmdCollectorConfig struct {
	Commands       []string `json:"commands"`
	Files          []string `json:"files"`
	ExcludeMetrics []string `json:"exclude_metrics"`
}

type CustomCmdCollector struct {
	metricCollector

	config         CustomCmdCollectorConfig
	cmdFieldsSlice [][]string
	files          []string
}

func (m *CustomCmdCollector) Init(config json.RawMessage) error {
	m.name = "CustomCmdCollector"
	m.parallel = true
	m.meta = map[string]string{
		"source": m.name,
		"group":  "Custom",
	}

	// Read configuration
	if len(config) > 0 {
		d := json.NewDecoder(bytes.NewReader(config))
		d.DisallowUnknownFields()
		if err := d.Decode(&m.config); err != nil {
			return fmt.Errorf("%s Init(): Error decoding JSON config: %w", m.name, err)
		}
	}

	// Setup
	if err := m.setup(); err != nil {
		return fmt.Errorf("%s Init(): setup() call failed: %w", m.name, err)
	}

	// Check if command can be executed
	for _, c := range m.config.Commands {
		cmdFields := strings.Fields(c)
		command := exec.Command(cmdFields[0])
		if _, err := command.Output(); err != nil {
			cclog.ComponentWarn(
				m.name,
				fmt.Sprintf("%s Init(): Execution of command \"%s\" failed: %v", m.name, command.String(), err))
			continue
		}
		m.cmdFieldsSlice = append(m.cmdFieldsSlice, cmdFields)
	}

	// Check if file can be read
	for _, fileName := range m.config.Files {
		if _, err := os.ReadFile(fileName); err != nil {
			cclog.ComponentWarn(
				m.name,
				fmt.Sprintf("%s Init(): Reading of file \"%s\" failed: %v", m.name, fileName, err))
			continue
		}
		m.files = append(m.files, fileName)
	}

	if len(m.files) == 0 && len(m.cmdFieldsSlice) == 0 {
		return fmt.Errorf("%s Init(): no metrics to collect", m.name)
	}
	m.init = true
	return nil
}

func (m *CustomCmdCollector) Read(interval time.Duration, output chan lp.CCMessage) {
	if !m.init {
		return
	}

	var wg sync.WaitGroup
	// Execute configured commands
	for _, cmdFields := range m.cmdFieldsSlice {
		wg.Add(1)
		go func() {
			command := exec.Command(cmdFields[0], cmdFields[1:]...)
			stdout, err := command.Output()
			if err != nil {
				cclog.ComponentError(
					m.name,
					fmt.Sprintf("Read(): Failed to read command output for command \"%s\": %v", command.String(), err),
				)
				return
			}

			// Read and decode influxDB line-protocol from command output
			metrics, err := lp.FromBytes(stdout)
			if err != nil {
				cclog.ComponentError(
					m.name,
					fmt.Sprintf("Read(): Failed to decode influx Message: %v", err),
				)
				return
			}
			for _, metric := range metrics {
				if slices.Contains(m.config.ExcludeMetrics, metric.Name()) {
					return
				}
				output <- metric
			}
				wg.Done()
		}()
	}

	// Read configured files
	for _, filename := range m.files {
		wg.Add(1)
		go func() {
			input, err := os.ReadFile(filename)
			if err != nil {
				cclog.ComponentError(
					m.name,
					fmt.Sprintf("Read(): Failed to read file \"%s\": %v\n", filename, err),
				)
				return
			}

			// Read and decode influxDB line-protocol from file
			metrics, err := lp.FromBytes(input)
			if err != nil {
				cclog.ComponentError(
					m.name,
					fmt.Sprintf("Read(): Failed to decode influx Message: %v", err),
				)
				return
			}
			for _, metric := range metrics {
				if slices.Contains(m.config.ExcludeMetrics, metric.Name()) {
					continue
				}
				output <- metric
			}
			wg.Done()
		}()
	}
	wg.Wait()
}

func (m *CustomCmdCollector) Close() {
	m.init = false
}
