package logparser

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/hpcloud/tail"
)

type Parser struct {
	logFilePath        string
	blockedDomains     map[string]bool
	tailer             *tail.Tail
	telemetryChan      chan map[string]interface{}
	blockedDomainsFile string
}

func NewParser(logFilePath, blockedDomainsFile string, telemetryChan chan map[string]interface{}) (*Parser, error) {
	p := &Parser{
		logFilePath:        logFilePath,
		blockedDomains:     make(map[string]bool),
		telemetryChan:      telemetryChan,
		blockedDomainsFile: blockedDomainsFile,
	}

	if err := p.loadBlockedDomains(); err != nil {
		return nil, fmt.Errorf("failed to load blocked domains: %w", err)
	}

	return p, nil
}

func (p *Parser) loadBlockedDomains() error {
	file, err := os.Open(p.blockedDomainsFile)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		domain := strings.TrimSpace(scanner.Text())
		if domain != "" && !strings.HasPrefix(domain, "#") {
			p.blockedDomains[domain] = true
		}
	}

	return scanner.Err()
}

func (p *Parser) Start() error {
	t, err := tail.TailFile(p.logFilePath, tail.Config{
		Follow:    true,
		ReOpen:    true,
		MustExist: false,
		Poll:      true,
	})
	if err != nil {
		return err
	}

	p.tailer = t

	go func() {
		for line := range t.Lines {
			p.parseLine(line.Text)
		}
	}()

	return nil
}

func (p *Parser) Stop() {
	if p.tailer != nil {
		p.tailer.Stop()
		p.tailer.Cleanup()
	}
}

func (p *Parser) parseLine(line string) {
	// Parse dnsmasq log line for queries
	// Example: Feb  1 12:00:00 dnsmasq[1234]: query[A] example.com from 192.168.1.100
	// Also handle AAAA queries: query[AAAA] example.com from 192.168.1.100
	re := regexp.MustCompile(`query\[(?P<type>A|AAAA)\]\s+(?P<domain>[^\s]+)\s+from\s+(?P<client>[^\s]+)`)
	matches := re.FindStringSubmatch(line)

	if len(matches) < 4 {
		// fmt.Printf("DNSMASQ NON-MATCH: %s\n", line)
		return // Not a query line we care about
	}

	// Map matches to names for clarity
	result := make(map[string]string)
	for i, name := range re.SubexpNames() {
		if i != 0 && name != "" {
			result[name] = matches[i]
		}
	}

	hostname := result["domain"]
	recordType := result["type"]
	clientIP := result["client"]

	// Filter out uid, config, and entries with slashes (internal dnsmasq metadata)
	if hostname == "uid" || hostname == "config" || strings.Contains(hostname, "/") {
		// fmt.Printf("DNSMASQ FILTERED: %s\n", hostname)
		return
	}

	if p.blockedDomains[hostname] {
		// fmt.Printf("DNSMASQ BLOCKED: %s\n", hostname)
		return
	}

	fmt.Printf("TELEMETRY: Analyzing DNS query for %s (%s) from %s\n", hostname, recordType, clientIP)

	select {
	case p.telemetryChan <- map[string]interface{}{
		"hostname":  hostname,
		"timestamp": time.Now().Unix(),
		"hits":      1,
	}:
	default:
		fmt.Printf("TELEMETRY: Channel full, dropping analysis for %s\n", hostname)
	}
}

func (p *Parser) UpdateBlockedDomains(newBlocked map[string]bool) {
	p.blockedDomains = newBlocked
}
