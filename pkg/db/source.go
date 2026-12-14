package db

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ip_checker/pkg/models"
)

var asnOrgPattern = regexp.MustCompile(`(?i)^AS([0-9]+)\s*(.*)$`)

var sourceInfoHTTPClient = &http.Client{Timeout: 5 * time.Second}

// GetSourceInfo determines the public egress IP and provider information.
// ipinfo's organization value is treated as an observed provider label, not
// as authoritative proof of the retail ISP.
func GetSourceInfo(ctx context.Context) (*models.SourceInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipinfo.io/json", nil)
	if err != nil {
		return nil, err
	}

	resp, err := sourceInfoHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ipinfo returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var info models.SourceInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, err
	}
	info.Org = strings.TrimSpace(info.Org)
	info.ASN, info.ASNOrg = parseASNOrg(info.Org)
	info.ProviderLabel = info.ASNOrg
	if info.ProviderLabel == "" {
		info.ProviderLabel = info.Org
	}
	return &info, nil
}

func parseASNOrg(value string) (uint64, string) {
	value = strings.TrimSpace(value)
	matches := asnOrgPattern.FindStringSubmatch(value)
	if len(matches) != 3 {
		return 0, ""
	}
	asn, err := strconv.ParseUint(matches[1], 10, 64)
	if err != nil {
		return 0, ""
	}
	return asn, strings.TrimSpace(matches[2])
}

// FormatLocation formats a source location for display.
func FormatLocation(info *models.SourceInfo) string {
	if info == nil || (info.City == "" && info.Country == "") {
		return "Unknown"
	}
	if info.City == "" {
		return info.Country
	}
	if info.Country == "" {
		return info.City
	}
	return fmt.Sprintf("%s, %s", info.City, info.Country)
}
