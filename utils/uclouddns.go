package utils

import (
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const ucloudAPI = "https://api.ucloud.cn"

type uResp map[string]any

var ucloudHTTPClient = &http.Client{Timeout: 30 * time.Second}

type ucloudProject struct {
	ID        string
	IsDefault bool
}

func getUCloudProjects(publicKey, privateKey string) ([]ucloudProject, error) {
	resp, err := uCall(publicKey, privateKey, "", "", map[string]string{"Action": "GetProjectList"})
	if err != nil {
		return nil, fmt.Errorf("UCloud 自动获取项目失败，请检查 GetProjectList 权限或手动填写 project_id: %w", err)
	}
	items, ok := resp["ProjectSet"].([]any)
	if !ok || len(items) == 0 {
		return nil, fmt.Errorf("UCloud 未返回可用项目，请手动填写 project_id")
	}
	if count, present := resp["ProjectCount"]; present {
		n, valid := ucloudRetCode(count)
		if !valid || n != len(items) {
			return nil, fmt.Errorf("UCloud 项目列表不完整，请手动填写 project_id")
		}
	}
	projects := make([]ucloudProject, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		id, valid := m["ProjectId"].(string)
		id = strings.TrimSpace(id)
		if !ok || !valid || id == "" || seen[id] {
			return nil, fmt.Errorf("UCloud 项目列表包含无效或重复的 ProjectId，请手动填写 project_id")
		}
		isDefault := false
		if value, present := m["IsDefault"]; present {
			isDefault, valid = value.(bool)
			if !valid {
				return nil, fmt.Errorf("UCloud 项目 %s 的 IsDefault 无效，请手动填写 project_id", id)
			}
		}
		seen[id] = true
		projects = append(projects, ucloudProject{ID: id, IsDefault: isDefault})
	}
	return projects, nil
}

// Public DNS and ACME use the configured, sole, or uniquely marked default
// project. Never choose the first entry from an ambiguous project list.
func resolveUCloudProjectID(publicKey, privateKey, projectID string) (string, error) {
	if id := strings.TrimSpace(projectID); id != "" {
		return id, nil
	}
	projects, err := getUCloudProjects(publicKey, privateKey)
	if err != nil {
		return "", err
	}
	if len(projects) == 1 {
		return projects[0].ID, nil
	}
	var defaultID string
	for _, project := range projects {
		if project.IsDefault {
			if defaultID != "" {
				return "", fmt.Errorf("UCloud 返回多个默认项目，请手动填写 project_id")
			}
			defaultID = project.ID
		}
	}
	if defaultID == "" {
		return "", fmt.Errorf("UCloud 存在多个项目且没有默认项目，请手动填写 project_id")
	}
	return defaultID, nil
}

func uSign(params map[string]string, privateKey string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "Signature" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params[k])
	}
	b.WriteString(privateKey)

	sum := sha1.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func uCall(publicKey, privateKey, projectID, region string, params map[string]string) (uResp, error) {
	if strings.TrimSpace(publicKey) == "" || strings.TrimSpace(privateKey) == "" {
		return nil, fmt.Errorf("UCloud public/private key must not be empty")
	}
	p := make(map[string]string, len(params)+4)
	for k, v := range params {
		p[k] = v
	}

	if region != "" {
		p["Region"] = region
	}

	if projectID != "" {
		p["ProjectId"] = projectID
	}

	p["PublicKey"] = publicKey
	p["Signature"] = uSign(p, privateKey)

	v := url.Values{}
	for k, val := range p {
		v.Set(k, val)
	}

	body := v.Encode()
	req, err := http.NewRequest("POST", ucloudAPI, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := ucloudHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, readErr
		}
		return nil, fmt.Errorf("ucloud http failed: status=%s action=%s body=%s", resp.Status, p["Action"], string(data))
	}

	var out uResp
	// Go 1.27 的 encoding/json 已使用 v2 引擎；保留 UseNumber 避免大整数精度丢失。
	decoder := json.NewDecoder(resp.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return nil, fmt.Errorf("ucloud response parse failed: action=%s: %w", p["Action"], err)
	}

	ret, ok := ucloudRetCode(out["RetCode"])
	if !ok {
		return out, fmt.Errorf("ucloud response missing valid RetCode: action=%s", p["Action"])
	}
	if ret != 0 {
		return out, fmt.Errorf("ucloud api failed: action=%s ret=%v msg=%v",
			p["Action"], out["RetCode"], out["Message"])
	}

	return out, nil
}

func ucloudRetCode(v any) (int, bool) {
	switch ret := v.(type) {
	case nil:
		return 0, false
	case json.Number:
		i, err := strconv.Atoi(ret.String())
		return i, err == nil
	case float64:
		return int(ret), ret == float64(int(ret))
	case string:
		if ret == "" {
			return 0, false
		}
		i, err := strconv.Atoi(ret)
		return i, err == nil
	default:
		return 0, false
	}
}
func normalizeUCloudDomain(domain string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
}

func normalizeUCloudRR(rootDomain, rr string) string {
	rootDomain = normalizeUCloudDomain(rootDomain)
	rr = strings.TrimSuffix(strings.TrimSpace(rr), ".")
	if rr == "" || rr == "@" {
		return "@"
	}
	if strings.EqualFold(rr, rootDomain) {
		return "@"
	}
	suffix := "." + rootDomain
	if rootDomain != "" && strings.HasSuffix(strings.ToLower(rr), suffix) {
		rr = rr[:len(rr)-len(suffix)]
		if rr == "" {
			return "@"
		}
	}
	return rr
}

func ucloudRRForDomain(rootDomain, domain, rr string) string {
	rootDomain = normalizeUCloudDomain(rootDomain)
	rr = normalizeUCloudRR(rootDomain, rr)
	if rr != "@" {
		return rr
	}
	return normalizeUCloudRR(rootDomain, domain)
}

// UpsertUCloudDNSRecord manages public UDNR records, not private UDNS zones.
// UDNR exposes add/delete rather than update, so a failed replacement restores
// the old record. Ambiguous record sets are left for the caller to resolve.
func UpsertUCloudDNSRecord(publicKey, privateKey, rootDomain, rr, recordType, value, projectID, region string, ttl int64) (bool, error) {
	if ttl <= 0 {
		ttl = 600
	}
	rootDomain = normalizeUCloudDomain(rootDomain)
	rr = normalizeUCloudRR(rootDomain, rr)
	recordType = strings.ToUpper(strings.TrimSpace(recordType))
	value = strings.TrimSpace(value)
	if rootDomain == "" || recordType == "" || value == "" {
		return false, fmt.Errorf("UCloud DNS root domain, record type and value must not be empty")
	}
	projectID, err := resolveUCloudProjectID(publicKey, privateKey, projectID)
	if err != nil {
		return false, err
	}
	name := rootDomain
	if rr != "@" {
		name = strings.ToLower(rr) + "." + rootDomain
	}
	call := func(params map[string]string) (uResp, error) {
		return uCall(publicKey, privateKey, projectID, region, params)
	}
	resp, err := call(map[string]string{"Action": "UdnrDomainDNSQuery", "Dn": rootDomain})
	if err != nil {
		return false, err
	}
	records, ok := resp["Data"].([]any)
	if !ok {
		return false, fmt.Errorf("UCloud DNS query returned invalid Data for %s", rootDomain)
	}
	var matches []map[string]any
	for _, item := range records {
		record, ok := item.(map[string]any)
		if !ok {
			return false, fmt.Errorf("UCloud DNS query returned invalid record for %s", rootDomain)
		}
		if !strings.EqualFold(normalizeUCloudRR(rootDomain, strAny(record["RecordName"])), rr) || !strings.EqualFold(strAny(record["DnsType"]), recordType) {
			continue
		}
		if strAny(record["Content"]) == value && strAny(record["TTL"]) == strconv.FormatInt(ttl, 10) {
			return false, nil
		}
		matches = append(matches, record)
	}
	if len(matches) > 1 {
		return false, fmt.Errorf("UCloud DNS has multiple %s records for %s; refusing ambiguous replacement", recordType, name)
	}
	params := map[string]string{
		"Action": "UdnrDomainDNSAdd", "Dn": rootDomain, "RecordName": name,
		"DnsType": recordType, "Content": value, "TTL": strconv.FormatInt(ttl, 10),
	}
	if len(matches) == 0 {
		_, err = call(params)
		return err == nil, err
	}
	old := matches[0]
	_, err = call(map[string]string{
		"Action": "UdnrDeleteDnsRecord", "Dn": rootDomain, "RecordName": name,
		"DnsType": recordType, "Content": strAny(old["Content"]),
	})
	if err != nil {
		return false, err
	}
	if priority := strAny(old["Prio"]); priority != "" {
		params["Prio"] = priority
	}
	if _, err = call(params); err == nil {
		return true, nil
	}
	params["Content"] = strAny(old["Content"])
	params["TTL"] = strAny(old["TTL"])
	if _, restoreErr := call(params); restoreErr != nil {
		return true, fmt.Errorf("UCloud DNS replacement failed: %w; restoring old record also failed: %v", err, restoreErr)
	}
	return false, fmt.Errorf("UCloud DNS replacement failed (old record restored): %w", err)
}

type uCDNDomain struct {
	ID        string
	CNAME     string
	AreaCode  string
	Status    string
	Exists    bool
	ProjectID string
}

func getUCloudCDNDomain(publicKey, privateKey, domain, projectID, region string) (uCDNDomain, error) {
	domain = normalizeUCloudDomain(domain)
	if domain == "" {
		return uCDNDomain{}, fmt.Errorf("UCloud CDN domain is empty")
	}
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		return getUCloudCDNDomainInProject(publicKey, privateKey, domain, projectID, region)
	}
	projects, err := getUCloudProjects(publicKey, privateKey)
	if err != nil {
		return uCDNDomain{}, err
	}
	var found uCDNDomain
	for _, project := range projects {
		d, err := getUCloudCDNDomainInProject(publicKey, privateKey, domain, project.ID, region)
		if err != nil {
			return uCDNDomain{}, fmt.Errorf("UCloud 查询项目 %s 的 CDN 域名失败，请检查权限或手动填写 project_id: %w", project.ID, err)
		}
		if d.Exists {
			if found.Exists {
				return uCDNDomain{}, fmt.Errorf("UCloud CDN 域名 %s 在多个项目中匹配，请手动填写 project_id", domain)
			}
			found = d
		}
	}
	return found, nil
}

func getUCloudCDNDomainInProject(publicKey, privateKey, domain, projectID, region string) (uCDNDomain, error) {
	// Filter by the exact domain so accounts with more than 100 domains work.
	// Query both standard CDN and dynamic CDN without hiding API errors.
	for _, dynamic := range []string{"false", "true"} {
		resp, err := uCall(publicKey, privateKey, projectID, region, map[string]string{
			"Action": "GetUcdnDomainConfig", "Domain.0": domain, "IsDcdn": dynamic,
		})
		if err != nil {
			return uCDNDomain{}, err
		}
		list, ok := resp["DomainList"].([]any)
		if !ok {
			return uCDNDomain{}, fmt.Errorf("UCloud CDN query returned invalid DomainList")
		}
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				return uCDNDomain{}, fmt.Errorf("UCloud CDN query returned invalid domain")
			}
			if normalizeUCloudDomain(strAny(m["Domain"])) == domain {
				return uCDNDomain{
					ID: strAny(m["DomainId"]), CNAME: strAny(m["Cname"]),
					AreaCode: strAny(m["AreaCode"]), Exists: true,
					Status:    strAny(m["Status"]),
					ProjectID: projectID,
				}, nil
			}
		}
	}
	return uCDNDomain{}, nil
}

func UploadUCloudCDNCert(dns DNSRecord, certName, certPEM, keyPEM string) error {
	dns.Domain = normalizeUCloudDomain(dns.Domain)
	certPEM = normalizeUCloudPEM(certPEM)
	keyPEM = normalizeUCloudPEM(keyPEM)
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return fmt.Errorf("UCloud invalid certificate/key: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return fmt.Errorf("UCloud invalid certificate: %w", err)
	}
	if err := leaf.VerifyHostname(dns.Domain); err != nil {
		return fmt.Errorf("UCloud certificate does not cover %s: %w", dns.Domain, err)
	}
	domain, err := getUCloudCDNDomain(dns.Key, dns.Secret, dns.Domain, dns.ProjectID, dns.Region)
	if err != nil {
		return err
	}
	if !domain.Exists || domain.ID == "" {
		return fmt.Errorf("UCloud CDN domain %s not found; configure it in the UCloud console first", dns.Domain)
	}
	if err := requireUCloudCDNEnabled(dns.Domain, domain.Status); err != nil {
		return err
	}
	// Upload and binding must stay in the project where the domain was found.
	dns.ProjectID = domain.ProjectID
	area := domain.AreaCode
	if area == "" {
		area = ucloudAreaCode(dns.Scope)
	}
	if area != "cn" && area != "abroad" && area != "all" {
		return fmt.Errorf("UCloud CDN unsupported area: %s", area)
	}
	userCert, caCert := splitUCloudCertChain(certPEM)
	uploadName := ucloudCertUploadName(certName, certPEM)
	params := map[string]string{
		"Action": "AddCertificate", "CertName": uploadName,
		"UserCert": userCert, "PrivateKey": keyPEM,
	}
	if caCert != "" {
		params["CaCert"] = caCert
	}
	if _, err := uCall(dns.Key, dns.Secret, dns.ProjectID, dns.Region, params); err != nil {
		return err
	}
	// AddCertificate does not return a certificate ID. UCDN accepts CertName;
	// CertId is optional in UpdateUcdnDomainHttpsConfigV2.
	params = map[string]string{
		"Action": "UpdateUcdnDomainHttpsConfigV2", "DomainId": domain.ID,
		"CertName": uploadName, "CertType": "ucdn",
	}
	if area == "cn" || area == "all" {
		params["HttpsStatusCn"] = "enable"
	}
	if area == "abroad" || area == "all" {
		params["HttpsStatusAbroad"] = "enable"
	}
	if resp, err := uCall(dns.Key, dns.Secret, dns.ProjectID, dns.Region, params); err != nil {
		// The domain can change state between the preflight check and binding.
		// Do not retry uploads or silently enable a stopped domain.
		if code, _ := ucloudRetCode(resp["RetCode"]); code == 44006 {
			return fmt.Errorf("UCloud 证书 %s 已上传，但域名 %s 当前状态不允许绑定 HTTPS；请在控制台确认加速状态为 enable（加速中）后重试，或直接绑定已上传的证书: %w", uploadName, dns.Domain, err)
		}
		return fmt.Errorf("UCloud certificate %s uploaded but HTTPS binding failed: %w", uploadName, err)
	}
	return nil
}

func requireUCloudCDNEnabled(domain, status string) error {
	var hint string
	switch status {
	case "enable":
		return nil
	case "check":
		hint = "域名审核中，请等待审核通过并开启加速"
	case "checkSuccess":
		hint = "域名审核已通过，请在控制台开启加速"
	case "checkFail":
		hint = "域名审核失败，请在控制台查看原因并处理"
	case "deploying", "enableing":
		hint = "域名正在部署或开启加速，请等待完成"
	case "disable", "disableing":
		hint = "域名已停止或正在停止加速，请在控制台确认后开启加速"
	case "delete", "deleteing":
		hint = "域名已删除或正在删除，请在控制台确认域名配置"
	case "":
		hint = "接口未返回域名状态，请在控制台确认加速状态"
	default:
		hint = "请在控制台检查域名状态"
	}
	return fmt.Errorf("UCloud CDN 域名 %s 状态为 %q，暂未上传证书：%s；状态达到 enable（加速中）后再重试 HTTPS 绑定", domain, status, hint)
}

func normalizeUCloudPEM(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\\n", "\n"), "\r\n", "\n"))
}
func splitUCloudCertChain(fullchain string) (userCert, caCert string) {
	fullchain = strings.ReplaceAll(fullchain, "\\n", "\n")
	fullchain = strings.ReplaceAll(fullchain, "\r\n", "\n")
	fullchain = strings.TrimSpace(fullchain)

	var blocks []string
	remaining := fullchain
	for {
		start := strings.Index(remaining, "-----BEGIN CERTIFICATE-----")
		if start < 0 {
			break
		}
		end := strings.Index(remaining[start:], "-----END CERTIFICATE-----")
		if end < 0 {
			break
		}
		end += start + len("-----END CERTIFICATE-----")
		blocks = append(blocks, strings.TrimSpace(remaining[start:end]))
		remaining = remaining[end:]
	}

	if len(blocks) == 0 {
		return fullchain, ""
	}
	userCert = blocks[0]
	if len(blocks) > 1 {
		caCert = strings.Join(blocks[1:], "\n")
	}
	return userCert, caCert
}

func ucloudCertUploadName(certName, certPEM string) string {
	base := sanitizeUCloudName(certName)
	if base == "" {
		base = "allinssl"
	}
	if len(base) > 32 {
		base = base[:32]
	}
	sum := sha256.Sum256([]byte(certPEM))
	return fmt.Sprintf("%s-%s-%d", base, hex.EncodeToString(sum[:])[:16], time.Now().Unix())
}

func sanitizeUCloudName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		case r == '.' || r == ' ':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}

// PostUCloudCDNAndDNS connects a domain already configured in the UCloud console.
// The public UCDN API catalog does not document creation or origin changes.
func PostUCloudCDNAndDNS(dns DNSRecord) error {
	dns.Domain = normalizeUCloudDomain(dns.Domain)
	dns.RootDomain = normalizeUCloudDomain(dns.RootDomain)
	if dns.RootDomain == "" || (dns.Domain != dns.RootDomain && !strings.HasSuffix(dns.Domain, "."+dns.RootDomain)) {
		return fmt.Errorf("UCloud CDN domain %s is outside DNS zone %s", dns.Domain, dns.RootDomain)
	}
	domain, err := getUCloudCDNDomain(dns.Key, dns.Secret, dns.Domain, dns.ProjectID, dns.Region)
	if err != nil {
		return err
	}
	if !domain.Exists {
		return fmt.Errorf("UCloud CDN domain %s not found; configure the domain and origin in the UCloud console first", dns.Domain)
	}
	if domain.CNAME == "" {
		return fmt.Errorf("UCloud CDN CNAME is empty for %s; wait for deployment in the UCloud console", dns.Domain)
	}
	dns.RecordType = "CNAME"
	dns.RR = ucloudRRForDomain(dns.RootDomain, dns.Domain, dns.SubDomain)
	dns.Content = domain.CNAME
	dns.TTL = 600
	_, err = DnsUpsertRecord(dns)
	return err
}
func ucloudAreaCode(scope int) string {
	if scope == 2 {
		return "cn"
	}
	if scope == 1 {
		return "all"
	}
	return "abroad"
}

func strAny(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
