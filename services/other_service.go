package services

import (
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	"nodes/config"
	"nodes/models"
	"nodes/models/vo"
	"nodes/utils"
)

func (s *service) GetServerDictsByType(t uint8) ([]models.ServerDict, error) {
	return s.repo.GetServerDictsByType(t)
}
func (s *service) ServerDictsDel(id string) error {
	return s.repo.ServerDictsDel(id)
}
func (s *service) PostServerDicts(d models.ServerDict) error {
	if d.ID == "" && utils.Node != nil {
		d.ID = utils.Node.Generate().String()
	}
	return s.repo.PostServerDicts(d)
}
func (s *service) GetServerSupplierApi() ([]models.ServerSupplierApi, error) {
	return s.repo.GetServerSupplierApi()
}
func (s *service) GetServerSupplierApiBySupplier(supplier string, cdn int) ([]models.ServerSupplierApi, error) {
	return s.repo.GetServerSupplierApiBySupplier(supplier, cdn)
}
func (s *service) ServerSupplierApiDel(id int) error {
	return s.repo.ServerSupplierApiDel(id)
}
func (s *service) PostServerSupplierApi(api models.ServerSupplierApi) error {
	return s.repo.PostServerSupplierApi(api)
}
func (s *service) GetServerUrl() ([]models.ServerUrl, error) {
	return s.repo.GetServerUrl()
}
func (s *service) ServerUrlDel(id string) error {
	return s.repo.ServerUrlDel(id)
}
func (s *service) PostServerUrl(urls models.ServerUrl) error {
	return s.repo.PostServerUrl(urls)
}
func (s *service) GetServerHost() ([]models.ServerHost, error) {
	return s.repo.GetServerHost()
}
func (s *service) GetServerHostByApp(app string) ([]models.ServerHost, error) {
	return s.repo.GetServerHostByApp(app)
}
func (s *service) ServerHostDel(id string) error {
	return s.repo.ServerHostDel(id)
}
func (s *service) PostServerHost(hosts models.ServerHost) error {
	return s.repo.PostServerHost(hosts)
}
func (s *service) textServerHostBySslAt() error {
	suppliers, err := s.repo.GetServerHostBySslAt(1)
	if err != nil {
		return err
	}
	var msgBuilder strings.Builder
	for _, supplier := range suppliers {
		msgBuilder.WriteString(supplier.Domain)
		msgBuilder.WriteString("\n")
	}

	cfg := config.AppConfig
	msg := msgBuilder.String()
	if msg != "" {
		if cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != "" {
			msg += "\n以上域名多次证书申请失败，请及时处理"
			if err := utils.SendTelegramMessage(cfg.Telegram.BotToken, cfg.Telegram.ChatID, msg); err != nil {
				log.Printf("failed to send Telegram message: %v", err)
			}
		}
		return nil
	}
	return nil
}
func (s *service) UploadCDNDomainCert() error {
	suppliers, err := s.repo.GetServerHostBySslAt(10)
	if err != nil {
		return err
	}
	if len(suppliers) == 0 {
		return fmt.Errorf("DomainCert no found")
	}
	parentIds := make([]int, 0)
	for _, supplier := range suppliers {
		parentIds = append(parentIds, supplier.ParentID)
	}
	if len(parentIds) == 0 {
		return fmt.Errorf("未找到匹配的父供应商")
	}

	parentSuppliers, err := s.repo.GetServerHostByParentId(parentIds)
	if err != nil {
		return err
	}
	parentMap := make(map[int]vo.ServerHostVo)
	for _, parentSupplier := range parentSuppliers {
		parentMap[parentSupplier.ID] = parentSupplier
	}
	cfg := config.AppConfig
	now := time.Now()
	email := "canmaxsend@gmail.com"
	if cfg != nil && cfg.Server.Email != "" {
		email = cfg.Server.Email
	}
	dns := utils.DNSRecord{}

	for _, supplier := range suppliers {
		parentSupplier := parentMap[supplier.ParentID]
		if parentSupplier.ID == 0 {
			log.Printf("未找到匹配的父供应商:%s", supplier.Domain)
			continue
		}
		rootDomain := utils.GetRootDomain(supplier.Domain)
		if rootDomain == "" {
			log.Printf("获取根域名失败:%s", supplier.Domain)
			continue
		}
		originDomain := supplier.OriginDomain
		if strings.Contains(supplier.OriginDomain, ":") {
			h, _, err := net.SplitHostPort(supplier.OriginDomain)
			if err == nil {
				originDomain = h
			}
		}
		dns = utils.DNSRecord{
			ProjectID:       supplier.ProjectID,
			Region:          supplier.Region,
			ParentProjectID: parentSupplier.ProjectID,
			ParentRegion:    parentSupplier.Region,
			T:               parentSupplier.Supplier,
			Tc:              supplier.Supplier,
			ParentKey:       parentSupplier.Key,
			ParentSecret:    parentSupplier.Secret,
			Key:             supplier.Key,
			Secret:          supplier.Secret,
			Domain:          supplier.Domain,
			RootDomain:      rootDomain,
			SubDomain:       strings.Replace(supplier.Domain, "."+rootDomain, "", 1),
			TTL:             600,
			OriginDomain:    originDomain,
			Scope:           supplier.Scope,
			Port:            443,
			IsDomain:        utils.IsDomain(originDomain),
			ParentEmail:     email,
			NowTime:         now,
		}

		if utils.IsEmail(parentSupplier.SupplierAccount) {
			dns.ParentEmail = parentSupplier.SupplierAccount
		}
		time, certificate, privateKey, err := utils.UploadCDNCert(dns, supplier.NewSslAt, supplier.Certificate, supplier.PrivateKey)
		if err != nil {
			log.Printf("%s 上传证书失败:%s", supplier.Domain, err)
			if !time.IsZero() {
				s.repo.PutServerHostById(supplier.ID, supplier.SslAt, time, certificate, privateKey)
			}
			if "hyl" != supplier.App && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != "" {
				msg := fmt.Sprintf("%s 上传证书失败:%s", supplier.Domain, err)
				if err := utils.SendTelegramMessage(cfg.Telegram.BotToken, cfg.Telegram.ChatID, msg); err != nil {
					log.Printf("Domain %s failed to send Telegram message: %v", supplier.Domain, err)
				}
			}
			continue
		}
		if !time.IsZero() {
			s.repo.PutServerHostById(supplier.ID, time, supplier.SslAt, certificate, privateKey)
		}
	}
	return nil
}
func (s *service) PutServerDomainA(ip, domain string, proxied bool) error {
	rootDomain := utils.GetRootDomain(domain)
	if rootDomain == "" {
		return fmt.Errorf("获取根域名失败")
	}
	supplier, err := s.repo.GetServerSupplierApiByIdV2(rootDomain)
	if err != nil || supplier.ID == 0 {
		return fmt.Errorf("父供应商不存在")
	}
	dns := utils.DNSRecord{
		ProjectID:    supplier.ProjectID,
		Region:       supplier.Region,
		T:            supplier.Supplier,
		ParentKey:    supplier.Key,
		ParentSecret: supplier.Secret,
		Domain:       domain,
		RootDomain:   rootDomain,
		SubDomain:    strings.Replace(domain, "."+rootDomain, "", 1),
		TTL:          600,
		OriginDomain: ip,
		RecordType:   "A",
		Proxied:      proxied,
		Content:      ip,
	}
	dns.RR = dns.SubDomain
	_, err = utils.DnsUpsertRecord(dns)
	if err != nil {
		return fmt.Errorf("域名创建更新失败:%s", err)
	}
	return nil
}
func (s *service) PostServerDomain(hosts models.ServerHost) error {
	if 0 == hosts.SupplierId {
		return fmt.Errorf("请选择供应商")
	}
	parentSupplier, err := s.repo.GetServerSupplierApiByIdV1(hosts.ParentID)
	if err != nil || parentSupplier.ID == 0 {
		return fmt.Errorf("父供应商不存在")
	}
	supplier, err := s.repo.GetServerSupplierApiById(hosts.SupplierId)
	if err != nil {
		return fmt.Errorf("子供应商不存在")
	}
	cfg := config.AppConfig

	email := parentSupplier.SupplierAccount
	if !utils.IsEmail(parentSupplier.SupplierAccount) {
		if cfg != nil && cfg.Server.Email != "" {
			email = cfg.Server.Email
		} else {
			email = "canmaxsend@gmail.com"
		}
	}
	rootDomain := utils.GetRootDomain(hosts.Domain)
	if rootDomain == "" {
		return fmt.Errorf("获取根域名失败")
	}
	originPort := 443
	originDomain := ""
	if strings.Contains(hosts.OriginDomain, "=") {
		d := strings.Split(hosts.OriginDomain, "=")
		hosts.OriginDomain = d[0]
		if "cloudflare" == supplier.Supplier {
			originDomain = d[1]
		}
	}
	if strings.Contains(hosts.OriginDomain, ":") {
		h, portStr, err := net.SplitHostPort(hosts.OriginDomain)
		if err == nil {
			if originDomain == "" {
				originDomain = h
			}
			originPort, err = strconv.Atoi(portStr)
			if err != nil {
				return fmt.Errorf("获取源站端口失败: %w", err)
			}
		}
	}
	if originDomain == "" {
		originDomain = hosts.OriginDomain
	}
	now := time.Now()
	dns := utils.DNSRecord{
		ProjectID:       supplier.ProjectID,
		Region:          supplier.Region,
		ParentProjectID: parentSupplier.ProjectID,
		ParentRegion:    parentSupplier.Region,
		T:               parentSupplier.Supplier,
		Tc:              supplier.Supplier,
		ParentKey:       parentSupplier.Key,
		ParentSecret:    parentSupplier.Secret,
		Key:             supplier.Key,
		Secret:          supplier.Secret,
		Domain:          hosts.Domain,
		RootDomain:      rootDomain,
		SubDomain:       strings.Replace(hosts.Domain, "."+rootDomain, "", 1),
		TTL:             600,
		OriginDomain:    originDomain,
		Scope:           hosts.Scope,
		Port:            443,
		IsDomain:        utils.IsDomain(originDomain),
		ParentEmail:     email,
		NowTime:         now,
	}
	isSsl := true
	var retErr error
	domainMu.Lock()
	dnsStep, ok := tjMap[hosts.Domain]
	domainMu.Unlock()
	if !ok {
		switch supplier.Supplier {
		case "ali":
			err = utils.PostAliCdnDomain(dns)
			if err != nil {
				return fmt.Errorf("阿里 CDN 源站创建更新失败:%s", err)
			}
		case "tencent":
			err = utils.PostTencentCDNAndDNS(dns)
			if err != nil {
				return fmt.Errorf("腾讯 CDN 源站创建更新失败:%s", err)
			}
		case "huawei":
			err = utils.PostHuaweiCdnDomain(dns)
			if err != nil {
				return fmt.Errorf("华为 CDN 源站创建更新失败:%s", err)
			}
		case "baidu":
			return fmt.Errorf("百度云DNS不支持API添加TXT记录，无法验证CDN域名所有者")
		case "ucloud":
			if err := utils.PostUCloudCDNAndDNS(dns); err != nil {
				return fmt.Errorf("UCloud CDN 域名接入失败: %w", err)
			}
		case "cloudflare":
			if strings.Contains(dns.SubDomain, ".") {
				return fmt.Errorf("cloudflare 域名代理不支持添加二级以上的域名，请使用二级域名")
			}
			dns.T = supplier.Supplier
			if dns.IsDomain {
				dns.RecordType = "CNAME"
			} else {
				dns.RecordType = "TXT"
			}
			dns.Proxied = true
			dns.RR = dns.SubDomain
			dns.Content = dns.OriginDomain
			_, err := utils.DnsUpsertRecord(dns)
			if err != nil {
				return fmt.Errorf("cloudflare 域名代理创建更新失败:%s", err)
			}
			err = utils.SetCFCacheRule(dns.ParentKey, rootDomain)
			if err != nil {
				return fmt.Errorf("cloudflare gateway规则创建失败:%s", err)
			}
			err = utils.SetCFRateLimitRule(dns.ParentKey, rootDomain)
			if err != nil {
				return fmt.Errorf("cloudflare 速率限制规则创建失败:%s", err)
			}
			err = utils.SetCFSSLMode(dns.ParentKey, rootDomain, "flexible")
			if err != nil {
				return fmt.Errorf("cloudflare SSL模式配置失败:%s", err)
			}
			if 443 != originPort && 80 != originPort {
				err = utils.SetCFOriginPortForSubdomain(dns.ParentKey, rootDomain, dns.SubDomain, int32(originPort))
				if err != nil {
					return fmt.Errorf("访问源站端口（%d）配置失败:%s", originPort, err)
				}
			}
			err = utils.SetCFOriginHostHeaderForSubdomain(dns.ParentKey, rootDomain, dns.SubDomain, dns.OriginDomain)
			if err != nil {
				retErr = fmt.Errorf("此错误可忽略,（域名已经成功代理）cloudflare origin host header配置失败(套餐权限不足，仅Enterprise套餐提供。升级计划来启用此功能)，请手动去源服务器配置添加代理域名:%s", err)
			}
			isSsl = false
		case "namesilo":
			return fmt.Errorf("namesilo云DNS不支持API添加TXT记录，无法验证CDN域名所有者")
		case "jdcloud":
			return fmt.Errorf("京东云DNS不支持API添加TXT记录，无法验证CDN域名所有者")
		}
		if isSsl {
			dnsStep = map[string]interface{}{
				"private_key": "",
				"certificate": "",
				"new_ssl_at":  time.Now(),
			}
			domainMu.Lock()
			tjMap[hosts.Domain] = dnsStep
			domainMu.Unlock()
		}
	}
	if isSsl {
		time, certificate, privateKey, err := utils.UploadCDNCert(dns, dnsStep.(map[string]interface{})["new_ssl_at"].(time.Time), dnsStep.(map[string]interface{})["certificate"].(string), dnsStep.(map[string]interface{})["private_key"].(string))
		if err != nil {
			if certificate != "" && privateKey != "" {
				domainMu.Lock()
				tjMap[hosts.Domain] = map[string]interface{}{
					"private_key": privateKey,
					"certificate": certificate,
					"new_ssl_at":  time,
				}
				domainMu.Unlock()
			}
			return err
		}
		domainMu.Lock()
		delete(tjMap, hosts.Domain)
		domainMu.Unlock()
		if time.IsZero() {
			time = now.AddDate(0, 0, 85)
		}
		hosts.SslAt = time
	}
	err = s.repo.PostServerHost(hosts)
	if err != nil {
		return err
	}
	return retErr
}
func (s *service) PutServerHostByDomain(domain []string) error {
	return s.repo.PutServerHostByDomain(domain)
}
func (s *service) ApiNelNet() error {
	cfg := config.AppConfig
	if cfg == nil {
		return nil
	}

	urls, err := s.repo.GetServerUrl()
	if err != nil {
		return err
	}
	if len(urls) == 0 {
		return nil
	}

	type probeResult struct {
		note    string
		id      string
		success bool
	}

	results := probeAll(urls, func(item models.ServerUrl) probeResult {
		ok, probeErr := utils.YCIpNelNet(item.Url)
		return probeResult{
			note:    fmt.Sprintf("%s: (err=%v)", item.Note, probeErr),
			id:      item.ID,
			success: ok,
		}
	})

	var msgBuilder strings.Builder
	hasMsg := false
	tempErrMap := make(map[string]uint)
	errIpMu.Lock()
	for _, r := range results {
		shouldAppend := false
		if !r.success {
			if _, exists := errUrlMap[r.id]; !exists {
				tempErrMap[r.id] = 1
			} else {
				tempErrMap[r.id] = errUrlMap[r.id]
				tempErrMap[r.id]++
				if tempErrMap[r.id] > 3 {
					shouldAppend = true
				}
			}
		}

		if shouldAppend {
			if hasMsg {
				msgBuilder.WriteByte('\n')
			}
			msgBuilder.WriteString(r.note)
			hasMsg = true
		}
	}
	errUrlMap = tempErrMap
	errIpMu.Unlock()
	msg := msgBuilder.String()
	if msg != "" && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != "" {
		msg += "\n以上接口不可访问，请及时处理"
		if err := utils.SendTelegramMessage(cfg.Telegram.BotToken, cfg.Telegram.ChatID, msg); err != nil {
			log.Printf("failed to send Telegram message: %v", err)
		}
	}
	return nil
}

func YCIpBC(errIpArr map[string]string, isSend bool) bool {
	cfg := config.AppConfig
	if cfg == nil || len(cfg.Node.URL) == 0 || len(errIpArr) == 0 {
		return false
	}

	type probeResult struct {
		name    string
		ip      string
		success bool
	}

	type endpoint struct{ ip, name string }
	endpoints := make([]endpoint, 0, len(errIpArr))
	for ip, name := range errIpArr {
		endpoints = append(endpoints, endpoint{ip: ip, name: name})
	}
	results := probeAll(endpoints, func(item endpoint) probeResult {
		r := probeResult{ip: item.ip, name: item.name}
		host, port, found := strings.Cut(item.ip, ":")
		if !found {
			// Treat malformed endpoint as skipped (not failed).
			r.success = true
			return r
		}
		if !utils.IsIP(host) {
			ips, err := utils.GetIPv4(host)
			if err != nil || len(ips) == 0 {
				return r
			}
			host = ips[0]
		}
		for _, u := range cfg.Node.URL {
			if ok, _ := utils.YCIpNelNet(fmt.Sprintf("%s/%s/%s", u, host, port)); ok {
				r.success = true
				break
			}
		}
		return r
	})

	var msgBuilder strings.Builder
	hasMsg := false
	tempErrIpMap := make(map[string]uint)
	for _, r := range results {
		shouldAppend := false
		errIpMu.Lock()
		if !r.success {
			errIpMap[r.ip]++
			tempErrIpMap[r.ip] = errIpMap[r.ip]
			if !isSend || errIpMap[r.ip] > 2 {
				shouldAppend = true
			}
		} else {
			delete(errIpMap, r.ip)
		}
		errIpMu.Unlock()

		if shouldAppend {
			if hasMsg {
				msgBuilder.WriteByte('\n')
			}
			msgBuilder.WriteString(r.name)
			msgBuilder.WriteString(" (")
			msgBuilder.WriteString(r.ip)
			msgBuilder.WriteString(")")
			hasMsg = true
		}
	}

	msg := msgBuilder.String()
	if msg != "" {
		errIpMu.Lock()
		errIpMap = tempErrIpMap
		errIpMu.Unlock()
		if isSend && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != "" {
			msg += "\n以上节点故障，请及时处理"
			if err := utils.SendTelegramMessage(cfg.Telegram.BotToken, cfg.Telegram.ChatID, msg); err != nil {
				log.Printf("failed to send Telegram message: %v", err)
			}
		}
		return false
	}
	return true
}
