# mypicture account rebuild plan

目标：把 `mypicture` 从公开图床 + 本地管理员模式，演进为账户中心驱动的个人图片管理系统。

账户中心：

- 账户控制台：`https://account.js.gripe/dashboard`
- 登录入口：`https://account.js.gripe/login`
- 账户 API：`https://gateway.js.gripe/api/v1/myaccount`
- 业务主键：只使用账户中心返回的 `user.id`
- 用户类型：`system_admin` 管全局客户端、策略和审计，`operator` 可协助用户账户操作，`member` 只管理自己的图片资产

## 当前已接入

当前版本已经增加账户中心客户端：

- `internal/account/client.go`
- 配置项：`account.enabled`、`account.base_url`
- 探针接口：`GET /api/account/me`

调用方式：

```bash
curl https://pic.js.gripe/api/account/me \
  -H "Authorization: Bearer <account-token>"
```

返回里的 `resource_owner_id` 就是后续图片、相册、标签、上传批次的 owner ID。

## 建议完全重做的范围

建议新建 vNext 数据模型，不再继续围绕本地 `admins` 作为业务身份扩展。

保留：

- Telegram / gateway 文件存储适配
- 图片 451 地区策略
- 敏感图片确认逻辑
- Cloudflare 缓存清理能力
- 现有上传链路中的 MIME、大小、hash、图片尺寸识别逻辑

移除或降级：

- 本地 `admins` 登录作为主身份
- 公开匿名上传作为默认模式
- 以 batch URL 作为主要管理入口

新增核心表：

```sql
CREATE TABLE user_profiles (
  user_id TEXT PRIMARY KEY,
  display_name TEXT NOT NULL DEFAULT '',
  quota_bytes INTEGER NOT NULL DEFAULT 1073741824,
  used_bytes INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE albums (
  id TEXT PRIMARY KEY,
  owner_user_id TEXT NOT NULL,
  name TEXT NOT NULL,
  visibility TEXT NOT NULL DEFAULT 'private',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

ALTER TABLE upload_batches ADD COLUMN owner_user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN owner_user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN album_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_images_owner_user_id ON images(owner_user_id);
CREATE INDEX idx_upload_batches_owner_user_id ON upload_batches(owner_user_id);
```

## API vNext

建议新增 `/api/v1/picture/*`：

- `GET /api/v1/picture/me`
- `GET /api/v1/picture/images`
- `POST /api/v1/picture/images`
- `GET /api/v1/picture/images/{id}`
- `PATCH /api/v1/picture/images/{id}`
- `DELETE /api/v1/picture/images/{id}`
- `GET /api/v1/picture/albums`
- `POST /api/v1/picture/albums`

所有个人管理接口必须要求：

```http
Authorization: Bearer <account-token>
```

服务端通过账户中心 `/me` 校验 token，然后用 `user.id` 过滤资源。

## 前端 vNext

建议完全重做前端为登录态应用：

- 未登录：跳转或引导到 `account.js.gripe`
- 已登录：图片列表、上传、相册、标签、策略、用量
- 管理员：通过账户中心 `role=system_admin` 显示全站审计和全局设置

更新为新角色后：

- `member`：只看到自己的图片、相册、标签、上传记录和用量。
- `system_admin`：看到全站策略、451 规则、存储后端、审计和客户端接入状态。
- `operator`：后续可做用户协助入口，但不能默认越权查看私人图片。
- `auditor`：如接入图片侧审计，只显示只读日志。

交互建议尽量组件化：

- 相册可见性、敏感标记、451 策略使用 segmented control 或 switch。
- 标签、权限范围、批量操作使用 chip 和按钮组。
- 上传说明、相册名、搜索关键词保留输入框，但列表过滤优先用菜单、开关和范围控件。

## 迁移顺序

1. 上线账户中心校验接口，保持旧功能不变。
2. 给 `images` 和 `upload_batches` 增加 `owner_user_id` 字段。
3. 新上传写入当前账户 `user.id`。
4. 列表和管理接口按 `owner_user_id` 隔离。
5. 老数据进入“未归属”池，由管理员批量分配给账户。
6. 前端切换到个人图片管理视图。
7. 本地 admin 登录降级为紧急维护入口或完全移除。

如果账户中心本次删除旧数据重建，mypicture 不应把旧本地 `admins` 或公开 batch URL 继续当作身份来源；新上传必须从账户中心 token 解析 `user.id` 后写入 owner 字段。旧图片建议进入未归属池，等业务后台完成后由 `system_admin` 人工分配或归档。
