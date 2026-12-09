# Gemini 商品接入记录

新增分类 `gemini`（线上分类 ID 2），以下四款均已在主站发布。

## 2026-12-09 Pro / Ultra 30TB 上游核对

- Pro 对应用户指定的 Autnine `gemini-pro`：商品 29 / SKU 34、`GEMINI_PRO_MONTH` / PH；现有本地商品 21 / SKU 21、映射 10 已匹配，保留映射。
- Ultra 30TB 对应用户指定的 Autnine `gemini-ultra-30tb`：商品 32 / SKU 37、`GEMINI_ULTRA_30TB`。上游渠道变更为 US，已核验后更新目录；不解除地区变化保护。
- 两款商品与 SKU 的当前采购成本对齐上游，避免旧成本快照低于当前采购费用而阻断后续新订单。
- 售价仍为 Pro 169 CNY / Ultra 30TB 1580 CNY；同步库存，保留现有图片、标题与其他配置。历史订单快照不回写。

## 2026-12-09 Ultra 20TB 渠道核对与售价调整

- 用户指定来源为 `https://autnine.com/products/gemini-ultra-20tb`。
- 已交叉核验公开商品和采购套餐：商品 31 / SKU 36，对应 `GEMINI_ULTRA_20TB` / JP；本地商品 22 / SKU 22、映射 11 当前已使用此渠道，无需新建或替换映射。
- 商品和 SKU 售价统一调整为 749 CNY，自动售价同步仍关闭。
- 保留线上已有标题、图片、详情、成本设置及其他商品配置，沿用现有自动采购和卡密交付流程；原有订单快照不变。

## 2026-12-04 库存同步

- 同一组 Gemini 商品的上游渠道已变更：Plus、Ultra 20TB 为 JP；Pro、Ultra 30TB 为 PH。已核验商品与 SKU 未变后更新配置，保留地区变动保护。
- 上游商品页已去掉美区标识；本地商品标题和详情同步移除过时措辞。
- 四款库存已通过既有接口刷新，并在前台确认可售。售价及图片保持原值，自动售价同步保持关闭。
- 采购桥 10 项测试通过，未创建测试订单或进行真实卡密采购。
- 本记录不包含采购账户余额、凭据、精确内部库存或操作备份内容。

以下为 2026-12-01 首次接入快照，当前渠道及采购价以上述同步记录及线上目录为准。

| 商品 slug | 本地商品/SKU | 上游商品/SKU | 采购套餐 | 售价 CNY | 核验成本 CNY |
| --- | --- | --- | --- | --- | --- |
| gemini-plus | 20 / 20 | 27 / 32 | GEMINI_PLUS_MONTH | 49 | 39 |
| gemini-pro | 21 / 21 | 29 / 34 | GEMINI_PRO_MONTH | 169 | 140 |
| gemini-ultra-20tb | 22 / 22 | 31 / 36 | GEMINI_ULTRA_20TB | 829 | 690 |
| gemini-ultra-30tb | 23 / 23 | 32 / 37 | GEMINI_ULTRA_30TB | 1580 | 1380 |

## 接入与交付

- 复用连接 1：`Autnine 卡台 · 966qjy`，内部地址 `http://autnine-bridge:8080`。
- 原始履约模式 `upstream`，上游原始类型 `auto`，不使用本地人工交付覆盖。
- 支付确认后沿用现有采购队列、成本核验、幂等采购及卡密交付流程。
- 保持 `auto_sync_price=false`，避免上游同步覆盖用户指定售价；采购可用量继续随上游套餐权限与余额计算。
- 所有商品均为一个月；本人 Google 账号当前不能有 Google AI 会员，不支持覆盖。Antigravity 资格以账号为准。
- 兑换页为 `https://966qjy.xyz`，按商品详情中的桌面 Chrome / Gemini 兑换助手指引处理。

## 代码、图片和操作

- 商品规格源：`deploy/autnine-bridge/gemini-products.json`，价格及上游 ID 从用户提供的 Autnine 商品接口与现有采购桥套餐接口交叉核验。
- 操作脚本：`scripts/add_gemini_products.py`。SSH 密码从 `DEPLOY_SSH_PASSWORD` 环境变量读取；管理员凭据复用本机已有访问文件，不写入仓库。
- 脚本先保存服务器数据库及采购桥备份，再追加目录、创建草稿、上传图片、设置价格和同步库存，全部通过后上架。重跑前必须核对线上状态和快照。
- 线上备份：`/opt/gptpaynow-autnine/backups/gemini-20261201-013702/`。备份含数据库，仅保存在服务器受限目录。
- 最终图片：`output/imagegen/gemini-20261201/*-no-region.webp`，首页封面和详情大图各四张；PNG 原图保存在同目录本地。
- 最终提示词：`output/imagegen/gemini-20261201/prompts-no-region.jsonl`。
- 图像生成使用 imagegen CLI，经用户指定的 `https://useaifor.me/v1` 和 `gpt-image-2`；8 张最终图片都不含地区文字或国旗。未将生成 API 密钥保存到文件。
- 本地操作结果与公开验证记录：`output/operations/gemini-20261201/`；完整线上目录快照用于恢复/核对，不整体覆盖仓库原目录。

## 验证

- 采购桥 10 项测试通过，包含四款 Gemini 套餐路由、重复请求仅交付一次、成本上涨拦截及原有采购保护。
- 公开商品接口核验分类、售价、自动交付模式和图片 URL；8 张图片 HTTP 200。
- 浏览器确认首页 4 张 Gemini 卡片；详情图加载成功，390px 移动端没有横向溢出。
- 采购桥容器状态 healthy。原有商品的标题、详情、价格、图片、分类和上下架状态均比对未变。
- 未创建真实订单或进行真实付费卡密采购；支付后的真实采购链路仍需实际订单验证。
