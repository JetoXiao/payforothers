# market.gptpaynow.com HTTPS

- DNS A 记录已核验为 `43.163.239.213`。
- 已有后台子站：ID 8，`market子站`。没有新建或改动其业务绑定。
- Nginx：`/etc/nginx/sites-available/market-gptpaynow`，通过同名链接启用。
- 仓库模板：`deploy/nginx/market-gptpaynow-https.conf`。
- HTTPS 反向代理到 `http://127.0.0.1:18003`，保留原始 Host，并传递客户端地址和 HTTPS 协议信息。
- HTTP 返回 308 跳转到同域 HTTPS，保留原路径和查询参数。
- ACME HTTP-01 验证目录：`/var/www/certbot`；验证路径单独放行。
- Let's Encrypt 证书：`/etc/letsencrypt/live/market.gptpaynow.com/fullchain.pem`，私钥仅保存在服务器。
- 证书到期：2027-03-02 07:14:40 UTC（北京时间 15:14:40）。
- `certbot.timer` 已启用并运行；复用既有 deploy hook `/etc/letsencrypt/renewal-hooks/deploy/reload-nginx.sh`，续签后 reload Nginx。
- 已同步后台子站证书状态 `/opt/payforothers-18003/cert-requests/status/8.json` 为 `issued`。
- 本次将误放在 active include 目录中的旧文件 `gptpaynow.bak-upload-20261127152309` 移到 `/etc/nginx/backups/`，消除重复 server name 警告；没有更改主站有效配置。

## 验证

- `nginx -t` 通过，Nginx reload 成功。
- 外网正常校验证书信任链、SAN、有效期，通过 TLS 1.3 访问。
- 首页、`/admin/login`、`/health` HTTP 200。
- HTTP 深层路径和查询参数 308 跳转验证通过。
- 主站 `www.gptpaynow.com/health` 同时返回 200。
- 浏览器首页截图：`output/operations/market-https-20261202/market-https-home.png`。

## 已有服务情况

子站“请求签发”辅助任务当前引用不存在的 `/opt/payforothers-18003/scripts/site-cert-helper.sh`，本次没有借此任务签发或修改其队列。证书已直接通过 Certbot 签发并交由独立的 `certbot.timer` 自动续期，不依赖该辅助任务。
