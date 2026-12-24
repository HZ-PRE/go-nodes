package services

import (
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodes/config"
	"nodes/models"
	"nodes/models/vo"
	"nodes/utils"
)

func (s *service) GetServerNodesById(id string) ([]vo.ServerNodeVo, error) {
	return s.repo.GetServerNodesById(id)
}
func (s *service) GetServersByApp(app string) ([]models.Server, error) {
	return s.repo.GetServersByApp(app)
}
func (s *service) CreateServerLog(item models.ServerLog) error {
	if utils.Node != nil {
		item.ID = uint(utils.Node.Generate().Int64())
	}
	return s.repo.CreateServerLog(item)
}

func (s *service) CreateServersNode(node models.ServerNode) error {
	now := time.Now()
	if node.ID == "" && utils.Node != nil {
		node.ID = utils.Node.Generate().String()
		node.CreatedAt = now
	}
	node.UpdatedAt = now
	node.InIP = strings.TrimSuffix(strings.TrimSpace(node.InIP), ",")
	node.OutIP = strings.TrimSpace(node.OutIP)
	node.InDomain = strings.TrimSpace(node.InDomain)
	node.InIPPwd = strings.TrimSpace(node.InIPPwd)
	node.InIPUser = strings.TrimSpace(node.InIPUser)
	node.OutIPPwd = strings.TrimSpace(node.OutIPPwd)
	node.OutIPUser = strings.TrimSpace(node.OutIPUser)
	if node.InIP == "" || node.OutIP == "" || !utils.IsDigitsAfterStrip(node.InIP) {
		return fmt.Errorf("in_ip and out_ip cannot be empty")
	}
	if node.InDomain != "" && !strings.Contains(","+node.InIP+",", ","+node.InDomainDNS+",") {
		err := s.repo.GetServersNodeByInDomain(node.ID, node.InDomain)
		if err != nil {
			return err
		}
		node.InDomainDNS = node.InIP
		if !utils.IsIP(node.InIP) {
			if !strings.Contains(node.InIP, ",") {
				return fmt.Errorf("入口ip格式错误,请使用英文逗号分隔多个ip")
			}
			ips := strings.Split(node.InIP, ",")
			if len(ips) == 0 {
				return err
			}
			node.InDomainDNS = ips[0]
		}
		err = s.PutServerDomainA(node.InDomainDNS, node.InDomain, false)
		if err != nil {
			return err
		}
	}
	return s.repo.CreateServersNode(node)
}
func (s *service) SetServersNodeDns(oldIp, newIp string) error {
	oldIp = strings.TrimSpace(oldIp)
	newIp = strings.TrimSpace(newIp)
	if oldIp == "" || newIp == "" || oldIp == newIp || !utils.IsIP(oldIp) || !utils.IsIP(newIp) {
		return fmt.Errorf("in_ip and out_ip cannot be empty")
	}
	node, err := s.repo.GetServersNodeByInIp(oldIp)
	if err != nil {
		return err
	}
	now := time.Now()
	node.InIP = newIp
	node.InDomainDNS = newIp
	node.UpdatedAt = now
	err = s.PutServerDomainA(node.InDomainDNS, node.InDomain, false)
	if err != nil {
		return err
	}
	return s.repo.UpdateServersNodeById(node.ID, node)
}
func (s *service) GetServerNodes() ([]vo.ServerNodeVo, error) {
	return s.repo.GetServerNodes()
}
func (s *service) GetServerNodesV1() ([]vo.ServerNodeVo, error) {
	return s.repo.GetServerNodesV1()
}
func (s *service) CreateServers(servers []models.Server, app string) error {
	now := time.Now()
	if servers == nil || len(servers) == 0 {
		count, err := s.repo.GetServersCountByApp(app)
		if err == nil && count > 0 {
			err = s.repo.ServerDeletes(now, app)
		}
		return nil
	}
	for i := range servers {
		servers[i].NodeID = servers[i].ID
		servers[i].ID = uint(utils.ParseBase36Fast2(fmt.Sprintf("%s%d", app, servers[i].ID)))
		servers[i].App = app
		servers[i].UpdatedAt = now
	}
	err := s.repo.CreateServers(servers)
	if err == nil {
		err = s.repo.ServerDeletes(now, app)
	}
	return err
}

func (s *service) CreateServerStat(stats []models.ServerStat) error {
	now := time.Now()
	for i := range stats {
		if utils.Node != nil {
			stats[i].ID = uint(utils.Node.Generate().Int64())
		}
		stats[i].CreatedAt = now
		stats[i].UpdatedAt = now
	}
	return s.repo.CreateServerStat(stats)
}

func (s *service) GetAppOnUser(start, end time.Time, flow uint) ([]vo.DaoVo, error) {
	return s.repo.GetAppOnUser(start, end, flow)
}

func (s *service) GetMaxOnUserByTime(h int) (*vo.DaoVo, error) {
	n := fmt.Sprintf("%s_%d", "GetMaxOnUserByTime", h)
	tjHMu.RLock()
	cached, ok := tjHMap[n]
	tjHMu.RUnlock()
	if ok {
		if out, castOK := cached.(*vo.DaoVo); castOK {
			return out, nil
		}
	}
	ret, err := s.repo.GetMaxOnUserByTime(h)
	if err == nil {
		tjHMu.Lock()
		tjHMap[n] = ret
		tjHMu.Unlock()
	}
	return ret, err
}

func (s *service) GetOnUserByTime(h int, app string) ([]vo.DaoVo, error) {
	n := fmt.Sprintf("%s_%s_%d", app, "GetOnUserByTime", h)
	tjHMu.RLock()
	cached, ok := tjHMap[n]
	tjHMu.RUnlock()
	if ok {
		if out, castOK := cached.([]vo.DaoVo); castOK {
			return out, nil
		}
	}
	ret, err := s.repo.GetOnUserByTime(h, app)
	if err == nil {
		tjHMu.Lock()
		tjHMap[n] = ret
		tjHMu.Unlock()
	}
	return ret, err

}

func (s *service) GetServerStatsByDay(ip string) ([]vo.DaoVo, error) {
	n := fmt.Sprintf("%s_%s", ip, "GetServerStatsByDay")
	tjMu.RLock()
	cached, ok := tjMap[n]
	tjMu.RUnlock()
	if ok {
		if out, castOK := cached.([]vo.DaoVo); castOK {
			return out, nil
		}
	}
	ret, err := s.repo.GetServerStatsByDay(ip)
	if err == nil {
		tjMu.Lock()
		tjMap[n] = ret
		tjMu.Unlock()
	}
	return ret, err
}

func (s *service) GetServerStatsByAppDay(app string) ([]vo.DaoVo, error) {
	n := fmt.Sprintf("%s_%s", app, "GetServerStatsByAppDay")
	tjMu.RLock()
	cached, ok := tjMap[n]
	tjMu.RUnlock()
	if ok {
		if out, castOK := cached.([]vo.DaoVo); castOK {
			return out, nil
		}
	}
	ret, err := s.repo.GetServerStatsByAppDay(app)
	if err == nil {
	}
	return ret, err
}

func (s *service) GetServerStats(start, end time.Time, flow, t uint) ([]vo.DaoVo, error) {
	return s.repo.GetServerStats(start, end, flow, t)
}

func (s *service) GetServerStatsInfo(ip string, start, end time.Time, flow uint) ([]vo.DaoVo, error) {
	return s.repo.GetServerStatsInfo(ip, start, end, flow)
}

func (s *service) GetServerLog(app string) ([]models.ServerLog, error) {
	return s.repo.GetServerLog(app)
}

func (s *service) GetServersByPort() ([]models.Server, error) {
	return s.repo.GetServersByPort()
}
func (s *service) GetNodeNelNet() (map[string]uint, error) {
	errIpMu.RLock()
	snapshot := make(map[string]uint, len(errIpMap))
	for k, v := range errIpMap {
		snapshot[k] = v
	}
	errIpMu.RUnlock()
	return snapshot, nil
}

func (s *service) SelNodeNelNet(ip, prot string) (map[string]any, error) {
	host := ip
	if !utils.IsIP(host) {
		ips, err := utils.GetIPv4(host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("no IPv4 address for %s", host)
		}
		host = ips[0]
	}
	result := YCIpBC(map[string]string{fmt.Sprintf("%s:%s", host, prot): ""}, false)
	err := fmt.Errorf("probe failed for %s:%s", ip, prot)
	if result {
		err = nil
	}
	return map[string]any{"ip": ip, "prot": prot, "result": result}, err
}
func (s *service) NodeNelNet() error {
	servers, err := s.repo.GetServers()
	if err != nil {
		return err
	}
	if len(servers) == 0 {
		return nil
	}

	type probeResult struct {
		name    string
		ip      string
		port    string
		success bool
	}

	results := probeAll(servers, func(item vo.ServerVo) probeResult {
		p := strconv.FormatUint(uint64(item.Port), 10)
		if p == "0" {
			p = "80"
		}
		ip := item.Host
		if item.Host == item.InDomain && "" != item.InDomainDNS {
			ip = item.InDomainDNS
		}
		r := probeResult{name: item.App + "_" + item.Name, port: p}
		if !utils.IsIP(ip) {
			ips, err := utils.GetIPv4(ip)
			if err != nil || len(ips) == 0 {
				r.success = true
				return r
			}
			ip = ips[0]
		}
		r.ip = ip
		if item.OutIP == item.InDomain || strings.Contains(","+item.InIP+",", ","+item.OutIP+",") {
			r.success = false
		} else {
			r.success, _ = utils.IpNelNet(ip, p)
		}
		return r
	})

	isErrIp := false
	errIpArr := make(map[string]string)
	for _, r := range results {
		key := fmt.Sprintf("%s:%s", r.ip, r.port)
		errIpMu.Lock()
		if r.success {
			delete(errIpMap, key)
		} else if _, exists := errIpArr[key]; !exists {
			errIpArr[key] = r.name
			isErrIp = true
		}
		errIpMu.Unlock()
	}
	if isErrIp {
		go YCIpBC(errIpArr, true)
	}
	return nil
}

func (s *service) NodeTenet() {
	nodes, err := s.repo.GetServerNodesV2()
	if err != nil {
		return
	}
	if len(nodes) == 0 {
		return
	}
	cfg := config.AppConfig
	if cfg == nil || len(cfg.Node.URL) == 0 {
		return
	}
	results := make([]string, len(nodes))

	var wg sync.WaitGroup
	sem := make(chan struct{}, 10) // 并发度 8，按需调整
	domainArr := []string{}
	for idx, node := range nodes {
		domainArr = append(domainArr, node.InDomain)
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, node models.ServerNode) {
			defer wg.Done()
			defer func() { <-sem }()

			var sb strings.Builder // 每个 goroutine 独占

			port := strconv.FormatUint(uint64(node.InIPPort), 10)
			// 1) 当前 DNS 能解析就直接跳过
			if YCIpBC(map[string]string{
				fmt.Sprintf("%s:%s", node.InDomainDNS, port): "",
			}, false) {
				results[idx] = ""
				return
			}

			ips := strings.Split(node.InIP, ",")
			if len(ips) <= 1 {
				results[idx] = ""
				return
			}

			// 2) 计数 + 决定是否输出
			isJxV1 := false
			domainMu.Lock()
			domainMap[node.InDomain]++
			if domainMap[node.InDomain]%3 == 1 {
				sb.WriteString(node.InDomain)
				sb.WriteString(" (")
				sb.WriteString(node.InDomainDNS)
				sb.WriteString(")")
				isJxV1 = true
			}
			domainMu.Unlock()

			// 3) 遍历候选 IP
			isJx := false
			for _, ip := range ips {
				if ip == node.InDomainDNS || !utils.IsIP(ip) {
					continue
				}
				if !YCIpBC(map[string]string{
					fmt.Sprintf("%s:%s", ip, port): "",
				}, false) {
					continue
				}

				isJx = true
				err := s.PutServerDomainA(ip, node.InDomain, false)
				if err == nil {
					s.repo.UpdateServersNodeById(node.ID,
						models.ServerNode{ID: node.ID, InDomainDNS: ip})
				} else if isJxV1 {
					sb.WriteString("域名解析失败：")
					sb.WriteString(err.Error())
				}

				domainMu.Lock() // 修正：写操作用 Lock
				delete(domainMap, node.InDomain)
				domainMu.Unlock()
				break
			}

			if !isJx && isJxV1 {
				sb.WriteString("无可用IP解析")
			}
			if isJxV1 {
				sb.WriteByte('\n')
			}
			results[idx] = sb.String()
		}(idx, node)
	}

	wg.Wait()

	// 按原顺序合并
	var msgBuilder strings.Builder
	for _, r := range results {
		msgBuilder.WriteString(r)
	}
	msg := msgBuilder.String()
	if msg != "" {
		if cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != "" {
			msg += "\n以上域名解析的IP故障，请及时处理"
			if err := utils.SendTelegramMessage(cfg.Telegram.BotToken, cfg.Telegram.ChatID, msg); err != nil {
				log.Printf("failed to send Telegram message: %v", err)
			}
		}
		for k := range domainMap {
			if slices.Contains(domainArr, k) {
				continue
			}
			domainMu.Lock()
			delete(domainMap, k)
			domainMu.Unlock()
		}
		return
	}
}
