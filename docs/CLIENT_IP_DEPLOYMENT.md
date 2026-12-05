# 访客 IP 与地区解析

## 代理链

本站部署为 Nginx → Docker 网关 → Gin。Gin 只有在 TCP 对端属于
`server.trusted_proxies` 时才解析 `X-Forwarded-For` / `X-Real-IP`。
仅信任 127.0.0.1 时，容器内收到的 Docker 网关会被误记为访客 IP。

- Compose 显式传递 `SERVER_TRUSTED_PROXIES`。部署时用 `docker network inspect`
  核实宿主机进入容器的网关，再设置精确 `/32`（IPv6 用 `/128`），不能信任全部地址或全部内网。
- 当前部署环境值由服务器 `.env` 保存，不将生产凭据写进仓库。
- `APP_BIND_HOST=127.0.0.1` 限制后端只接受本机访问；其他容器沿原 Docker 网络使用 `app:8080`。
- Nginx 将 `X-Real-IP` 与 `X-Forwarded-For` 设置为 `$remote_addr`，覆盖客户端传入的转发头。
- 若流量经过 Cloudflare，先在商城代理 location 引入
  `/etc/nginx/snippets/gptpaynow-cloudflare-realip.conf`。仅官方边缘 IP 段可通过
  `CF-Connecting-IP` 改写 `$remote_addr`，直连客户端提交同名头不会生效。
- 仓库网段来源：`https://www.cloudflare.com/ips-v4` 与 `/ips-v6`，2026-12-04 核验。
  上游调整网段时，应从这两个官方来源重新核对更新并运行 `nginx -t`。

## 地区查询

参考 `useAiDoAnything` 的 `ipwho.is` 实现，使用 `ipwho.is` 主查询、`ipapi.co`
备用查询。每个查询最多 1.2 秒，仅查询有效公网 IP，拒绝错误响应或返回其他 IP 的结果。
成功缓存 24 小时，失败只缓存 1 分钟；缓存条目最多 4096。

访问记录保存真实 IP 后，展示“国家 · 地区 · 城市”。查询服务不可用时仍保存 IP，
地区显示“公网（地区未解析）”，后续访问可再次解析。

## 验证与历史记录

- 单元测试：可信代理 CIDR 校验、Docker 网关、IPv4/IPv6、伪造头拒绝、备用查询及失败重试。
- 部署后从公网访问已绑定子站，再通过管理员访问记录核对，不能用伪造公网 IP 生成验收数据。
- 历史记录仅保存 Docker 网关时，无法可靠推断原用户 IP。保留原记录，不用服务器 IP 或猜测地址回填。

## 主站访问记录（2026-12-05）

- 原中间件跳过 `SourceSiteID=0`，导致主站虽能正常下单却没有访问记录。
  现对主站根域及 www 的成功店面 API 请求记录 `site_id=0`，保持订单归属不变。
- “全部来源”包括主站，超级管理员可通过“主站 / 未归属”筛选；子站管理员仍只能查看授权子站。
  支付服务域名、未启用域名及未授权的其他租户不因此记入主站。
- 同 IP 合并限定同域名、同北京时间日期、60 分钟内；不把午夜后的访问合并进前一天记录。
- 写入失败记录 `site_visit_record_failed` 日志，包含请求 ID、域名和站点 ID，不写访问令牌或请求正文。
- 如需恢复修复前记录，仅可使用能与真实访问日志交叉验证的事实；不能按订单数量生成访问人数，
  不能把推测地址或缺失时间回填成真实访问。
