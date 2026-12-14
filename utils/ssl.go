package utils

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"nodes/config"
	"strings"
	"time"

	"github.com/go-acme/lego/challenge"
	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge/dns01"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/providers/dns/alidns"
	"github.com/go-acme/lego/v4/providers/dns/baiducloud"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/providers/dns/huaweicloud"
	"github.com/go-acme/lego/v4/providers/dns/jdcloud"
	"github.com/go-acme/lego/v4/providers/dns/namesilo"
	"github.com/go-acme/lego/v4/providers/dns/tencentcloud"
	"github.com/go-acme/lego/v4/providers/dns/ucloud"
	"github.com/go-acme/lego/v4/registration"
)

type MyUser struct {
	Email        string
	Registration *registration.Resource
	key          crypto.PrivateKey
}

func (u *MyUser) GetEmail() string {
	return u.Email
}

func (u *MyUser) GetRegistration() *registration.Resource {
	return u.Registration
}

func (u *MyUser) GetPrivateKey() crypto.PrivateKey {
	return u.key
}

func newDNSProvider(t, key, secret string) (challenge.Provider, error) {
	return newDNSProviderWithProject(t, key, secret, "", "")
}

func newDNSProviderWithProject(t, key, secret, projectID, region string) (challenge.Provider, error) {
	switch t {
	case "ali":
		cfg := alidns.NewDefaultConfig()
		cfg.APIKey = key
		cfg.SecretKey = secret
		return alidns.NewDNSProviderConfig(cfg)
	case "tencent":
		cfg := tencentcloud.NewDefaultConfig()
		cfg.SecretID = key
		cfg.SecretKey = secret
		return tencentcloud.NewDNSProviderConfig(cfg)
	case "huawei":
		cfg := huaweicloud.NewDefaultConfig()
		cfg.AccessKeyID = key
		cfg.SecretAccessKey = secret
		return huaweicloud.NewDNSProviderConfig(cfg)
	case "baidu":
		cfg := baiducloud.NewDefaultConfig()
		cfg.AccessKeyID = key
		cfg.SecretAccessKey = secret
		return baiducloud.NewDNSProviderConfig(cfg)
	case "ucloud":
		resolvedProjectID, err := resolveUCloudProjectID(key, secret, projectID)
		if err != nil {
			return nil, err
		}
		cfg := ucloud.NewDefaultConfig()
		cfg.PublicKey = key
		cfg.PrivateKey = secret
		cfg.ProjectID = resolvedProjectID
		cfg.Region = region
		return ucloud.NewDNSProviderConfig(cfg)
	case "cloudflare":
		cfg := cloudflare.NewDefaultConfig()
		cfg.AuthToken = key
		cfg.PropagationTimeout = 6 * time.Minute
		return cloudflare.NewDNSProviderConfig(cfg)
	case "namesilo":
		cfg := namesilo.NewDefaultConfig()
		cfg.APIKey = key
		return namesilo.NewDNSProviderConfig(cfg)
	case "jdcloud":
		cfg := jdcloud.NewDefaultConfig()
		cfg.AccessKeyID = key
		cfg.AccessKeySecret = secret
		return jdcloud.NewDNSProviderConfig(cfg)
	}

	return nil, fmt.Errorf("unsupported provider")
}
func GetCertificate(t, domain, email, id, secret string) (*certificate.Resource, error) {
	return getCertificateWithProject(t, domain, email, id, secret, "", "")
}

func getCertificateWithProject(t, domain, email, id, secret, projectID, region string) (*certificate.Resource, error) {
	provider, err := newDNSProviderWithProject(t, id, secret, projectID, region)
	if err != nil {
		return nil, err
	}
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}

	user := &MyUser{
		Email: email,
		key:   privateKey,
	}

	con := lego.NewConfig(user)
	con.Certificate.KeyType = certcrypto.RSA2048

	client, err := lego.NewClient(con)
	if err != nil {
		return nil, err
	}
	cfg := config.AppConfig
	// 使用当前网络已验证可达的解析器，避免不可达的备用 DNS 阻塞预检查。
	nameservers := []string{cfg.ServerDns}
	log.Printf("[%s] DNS-01 precheck mode=recursive-rd-v1 nameservers=%s", domain, strings.Join(nameservers, ","))
	// 当前 lego 的 RecursiveNSsPropagationRequirement 使用 RD=0 查询。
	// 显式发起递归查询，要求每个解析器均返回本次挑战的 TXT，不能仅检查缓存。
	err = client.Challenge.SetDNS01Provider(
		provider,
		dns01.AddDNSTimeout(60*time.Second),
		dns01.AddRecursiveNameservers(nameservers),
		dns01.WrapPreCheck(func(domain, fqdn, value string, _ dns01.PreCheckFunc) (bool, error) {
			err := checkRecursiveTXT(fqdn, value, nameservers, 10*time.Second)
			if err != nil {
				log.Printf("[%s] DNS-01 recursive precheck failed: %v", domain, err)
			}
			return err == nil, err
		}),
	)
	if err != nil {
		return nil, err
	}
	reg, err := client.Registration.Register(registration.RegisterOptions{
		TermsOfServiceAgreed: true,
	})
	if err != nil {
		return nil, err
	}
	user.Registration = reg

	req := certificate.ObtainRequest{
		Domains: []string{domain},
		Bundle:  true,
	}

	certificates, err := client.Certificate.Obtain(req)
	if err != nil {
		return nil, err
	}
	return certificates, nil
}
func GetCertExpireTime(certPEM []byte) (time.Time, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return time.Time{}, fmt.Errorf("failed to parse certificate PEM")
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, err
	}

	return cert.NotAfter, nil
}
func UploadCDNCert(dns DNSRecord, expireTime time.Time, certificate, privateKey string) (time.Time, string, string, error) {
	if expireTime.IsZero() || certificate == "" || privateKey == "" {
		cert, err := getCertificateWithProject(dns.T, dns.Domain, dns.ParentEmail, dns.ParentKey, dns.ParentSecret, dns.ParentProjectID, dns.ParentRegion)
		if err != nil {
			if strings.Contains(err.Error(), "already issued for this exact set of identifiers in the last") {
				return time.Time{}, "", "", nil
			}
			return time.Time{}, "", "", fmt.Errorf("无法获取证书:%s", err)
		}
		certificate = string(cert.Certificate)
		privateKey = string(cert.PrivateKey)
		expireTime, err = GetCertExpireTime(cert.Certificate)
		if err != nil {
			return time.Time{}, "", "", err
		}
	}
	switch dns.Tc {
	case "ali":
		certName := strings.ReplaceAll(dns.Domain, ".", "_") + fmt.Sprintf("-%d%02d%02d", dns.NowTime.Year(), dns.NowTime.Month(), dns.NowTime.Day())
		err := UploadAliCDNCert(dns.Key, dns.Secret, dns.Domain, certName, certificate, privateKey)
		if err != nil {
			if strings.Contains(err.Error(), "CertNameAlreadyExists") {
				return expireTime, certificate, privateKey, nil
			}
			return expireTime, certificate, privateKey, fmt.Errorf("无法将证书上传到CDN:%s", err)
		}
	case "tencent":
		certName := strings.ReplaceAll(dns.Domain, ".", "_") + "_letsencrypt"
		err := UploadTencentCDNCert(dns, certName, certificate, privateKey)
		if err != nil {
			return expireTime, certificate, privateKey, fmt.Errorf("无法将证书上传到CDN:%s", err)
		}
	case "huawei":
		certName := strings.ReplaceAll(dns.Domain, ".", "_")
		err := UploadHuaweiCDNCert(dns, certName, certificate, privateKey)
		if err != nil {
			return expireTime, certificate, privateKey, fmt.Errorf("无法将证书上传到CDN:%s", err)
		}
	case "baidu":
		return expireTime, certificate, privateKey, fmt.Errorf("百度云DNS不支持创建证书")
	case "ucloud":
		certName := strings.ReplaceAll(dns.Domain, ".", "_") + "_letsencrypt"
		err := UploadUCloudCDNCert(dns, certName, certificate, privateKey)
		if err != nil {
			return expireTime, certificate, privateKey, fmt.Errorf("无法将证书上传到CDN:%s", err)
		}
	case "namesilo":
		return expireTime, certificate, privateKey, fmt.Errorf("namesilo云DNS不支持创建证书")
	case "jdcloud":
		return expireTime, certificate, privateKey, fmt.Errorf("京东云DNS不支持创建证书")
	}

	return expireTime, certificate, privateKey, nil
}
