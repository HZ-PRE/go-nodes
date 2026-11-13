浏览器访问 http://localhost:8080

## UCloud DNS、CDN 和证书

升级已有数据库前，执行 `migrations/20261113_ucloud_supplier.sql`，添加供应商的 `project_id` 和 `region` 字段；新库的 `public.sql` 已包含这两列。

- 供应商标识为 `ucloud`，`key` 填 PublicKey，`secret` 填 PrivateKey；CDN 供应商设置 `cdn=1`。`project_id` 可留空自动获取，显式填写时优先使用该值并跳过项目查询。
- 自动获取通过 `GetProjectList` 查询当前凭据可见的项目：公网 DNS 和 ACME 使用唯一项目，或多个项目中的唯一默认项目；CDN 在各项目内按域名查询静态/全站加速配置，使用唯一匹配的项目完成证书上传和绑定，即使它不是默认项目。自动结果仅用于本次操作，不写回供应商配置。
- 自动获取需要 `GetProjectList` 权限，CDN 定位还需要查询各项目域名的权限。项目列表为空/不完整、DNS 无唯一默认项目、CDN 匹配多个项目，或查询失败时均返回明确错误；可手动填写 `project_id` 消除歧义或跳过列表查询。子账户仅有一个可见项目时也可自动获取。
- `region` 可留空：当前公网 DNS、CDN 和证书接口不要求指定区域，因此不调用区域列表接口、不猜测机房。它与 CDN 国内/海外加速范围不同；显式配置仍会传递给业务接口。
- 父供应商负责公网 DNS 和 ACME DNS-01 验证，子供应商负责 CDN 与证书。两者分别使用自己的凭据、项目和区域，可跨账户或搭配其他 DNS 厂商。
- 公网解析使用 UDNR 的 `UdnrDomainDNSQuery`、`UdnrDomainDNSAdd`、`UdnrDeleteDnsRecord`，支持 A、AAAA、CNAME、TXT 等记录的新增、幂等检查和单条替换。替换失败会尝试恢复原记录；有多个同名同类型记录且不能直接复用时返回错误，避免误改记录集。公网 DNS 不使用私有 UDNS Zone 接口。
- CDN 域名和源站须先在控制台配置。本程序查询静态/全站加速域名的 CNAME 并写入父供应商 DNS，域名不存在或 CNAME 尚未分配时明确报错。源站配置以控制台为准，本程序不自动修改。
- 证书申请沿用现有 ACME 流程；上传时校验证书、私钥和域名，拆分叶证书/CA 链，用 `AddCertificate` 上传，再通过 `UpdateUcdnDomainHttpsConfigV2` 按证书名绑定。按实际 CDN 加速区域开启 HTTPS，不将全球绑定失败降级为仅国内成功。定时续期使用同一上传流程。
- 上传前检查 CDN 的 `Status`，仅 `enable`（加速中）允许继续。审核中、部署中、停止加速、删除中及未知状态会给出明确提示，不重复上传证书，也不自动开启已停止的域名。已申请的证书仍通过原有返回值交给调用方保存重试；如果状态在上传后变化导致绑定返回 `44006`，错误会保留已上传证书名称，可在控制台恢复加速后直接绑定该证书。

2026-11-13 核查官网：以下创建、回源文档只有控制台操作步骤；当前公开 API 索引和官方 Go SDK 未列出创建域名、修改源站的 API 定义，故不调用未经核实的 `CreateUcdnDomain` / `UpdateUcdnDomainConfig` 等接口。

| 用途 | 官方文档 |
| --- | --- |
| 自动查询账户项目 | [GetProjectList](https://docs.ucloud.cn/api/summary/get_project_list) |
| 创建加速域名（控制台步骤） | [创建加速域名](https://docs.ucloud.cn/ucdn/quick/create) |
| 修改源站、端口、Host、协议（控制台步骤） | [回源配置](https://docs.ucloud.cn/ucdn/domain/config/config) |
| 公开接口列表 | [UCDN API 索引](https://docs.ucloud.cn/api/ucdn-api/index) |
| 查询加速域名及源站配置 | [GetUcdnDomainConfig](https://docs.ucloud.cn/api/ucdn-api/get_ucdn_domain_config) |
| 上传证书 | [AddCertificate](https://docs.ucloud.cn/api/ucdn-api/add_certificate) |
| 绑定证书 | [UpdateUcdnDomainHttpsConfigV2](https://docs.ucloud.cn/api/ucdn-api/update_ucdn_domain_https_config_v2) |
| 公网 DNS 解析 | [UDNR API 索引](https://docs.ucloud.cn/api/udnr-api/index) |

无需云账户的回归测试：`go test ./... -timeout 60s`。上线前仍需使用自己的 UCloud 账户验证授权、域名状态及 HTTPS 部署结果。

### UCloud 缓存规则（指定后缀缓存，其余不缓存）

项目中阿里 CDN 的 `filetype_based_ttl_set` 将 `aliCDNCacheFileTypes` 中的后缀缓存 86400 秒，权重为 99，并关闭源站缓存时间优先及跟随源站缓存时间。UCloud 可在控制台「域名配置 → 基础设置 → 缓存配置」中添加以下规则；当前程序未自动下发此规则。

| 配置项 | 值 |
| --- | --- |
| 网站元素 | 自定义 |
| 路径模板 | 使用下方模板 |
| 支持正则 | 关闭，使用 UCloud 路径模板模式 |
| 是否缓存 | 开启 |
| 缓存时间 | 1 天（86400 秒） |
| 遵循源站 | 关闭 |
| 优先级 | 放在通用 `/*` 规则上方；UCloud 按自上而下顺序匹配，无需填写阿里的权重 99 |

```text
/*.(html|ts|7z|avi|avif|apk|bin|bmp|bz2|class|css|csv|doc|docx|dmg|ejs|eot|eps|exe|flac|gif|gz|ico|iso|jar|jpg|jpeg|js|mid|midi|mkv|mp3|mp4|ogg|otf|pdf|pict|pls|png|ppt|pptx|ps|rar|svg|svgz|swf|tar|tif|tiff|ttf|webm|webp|woff|woff2|xls|xlsx|zip|zst)
```

按自上而下顺序配置两条规则：

| 顺序 | 匹配范围 | 是否缓存 | 缓存时间 | 遵循源站 |
| --- | --- | --- | --- | --- |
| 1（最高） | 上述 58 种文件后缀 | 开启 | 1 天（86400 秒） | 关闭 |
| 2（兜底） | `/*`，所有其他路径 | 关闭 | 0 秒（关闭缓存时不生效） | 关闭 |

将原有「所有文件缓存 30 天」规则改成第二条不缓存规则，并移除其他会影响这两条规则的缓存规则。无扩展名路径（包括首页 `/`）、API 路径及未列出的后缀均由第二条处理，不缓存。这里按请求路径后缀匹配，例如 `/api/export.csv` 仍命中第一条。

「去参数缓存」沿用现有配置。保存弹窗后，在域名配置页面点击「确认配置」；要立即清除旧缓存，还需刷新相应 URL 或目录。以上是 UCloud 控制台配置说明，尚未下发云端，也未修改阿里 CDN 的代码。

规则按 UCloud 官方[缓存配置说明](https://docs.ucloud.cn/ucdn/domain/config/cache)及其路径模板示例整理，尚未在真实账户提交验证；两家 CDN 对源站 `Cache-Control: no-cache/no-store` 等响应头的处理仍以各自产品行为为准。

## Go 1.27

使用 Go 1.27 或更新版本构建。项目已在 Go 1.27.3 上验证，升级依据见 [Go 1.27 发布说明](https://go.dev/doc/go1.27)。

- `encoding/json` 在 1.27 中默认使用新的 v2 引擎，保持原有 JSON 语义。UCloud 成功响应直接从响应体解析，移除完整响应缓冲及字符串转换，并保留 `UseNumber` 的大整数精度。
- HTTP 探测复用共享连接池并启用 HTTP/2。1.27 的 HTTP/1 响应关闭会有限量排空未读内容，使小响应也能复用连接，无需下载整个探测页面。
- 域名回退解析使用 1.27 新增的 `strings.CutLast`，避免 `Split` 切片和 `Join` 拼接。
- 探测任务使用固定 worker 池及 `sync.WaitGroup.Go`（1.25 引入），并发数参考 `GOMAXPROCS` 的运行时 CPU 配额，最少为 4。DNS 失败或没有 IPv4 地址时正常返回失败结果，避免丢失结果导致等待不退出。
- Go 1.27 的内存分配和 DEFLATE 压缩优化由工具链自动提供；实际收益需要结合生产负载测量。

回归测试使用 1.27 新增的 `httptest.NewTestServer` 内存网络及 `synctest.Sleep`，覆盖连接复用、超时、JSON 精度、探测并发和失败路径。测试不需要数据库或云账户：

```powershell
go test ./... -timeout 60s
go test -race ./... -timeout 60s
go vet ./...
```

## 发布

```bash
go mod tidy 
# linux构建
$env:GOOS="linux"  
$env:GOARCH="arm64" #根据环境配置
$env:GOARCH="amd64" #根据环境配置 阿里是
go build -o nodes
go run .
# win构建
$env:GOOS="windows"
$env:GOARCH="amd64" 
go build -o nodes.exe
```

## 运行

```bash
./gotool
```
