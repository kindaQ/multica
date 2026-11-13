# 从源码构建并部署

在源码仓库执行 `make selfhost-build`。入口由 `scripts/selfhost-build.sh` 实现，读取部署目录现有 Compose 配置和 `.env`，使用源码目录的 Dockerfile 构建前后端。两份镜像成功后才更新 `:dev` 标签并启动服务，原镜像保留为 `:previous`。构建和健康检查失败均返回非零退出码。

## 参数

| Make 参数 | 默认值 | 用途 |
| --- | --- | --- |
| `SELFHOST_SOURCE_DIR` | 当前仓库目录 | 构建源码目录 |
| `SELFHOST_DEPLOY_DIR` | 源码目录 | Compose 配置与 `.env` 所在目录 |
| `SELFHOST_MIRROR` | `official` | 选择 `official` 或 `cn` 依赖源 |
| `SELFHOST_BUILD_NETWORK` | `default` | Docker 构建网络，可设置为 `host` |
| `SELFHOST_APK_MIRROR` | 随镜像源选择 | Alpine 仓库根地址，包含 `/alpine` |
| `SELFHOST_GOPROXY` | 随镜像源选择 | Go 模块代理 |
| `SELFHOST_NPM_REGISTRY` | 随镜像源选择 | pnpm、npm 和 Corepack 下载地址 |
| `VERSION` | 源码 Git 版本描述 | 后端与前端版本标识 |
| `COMMIT` | 源码 HEAD | 镜像与后端提交标识 |
| `DATE` | 当前 UTC 时间 | CLI 构建时间 |

`cn` 使用 `https://mirrors.aliyun.com/alpine`、`https://goproxy.cn,direct`、`https://registry.npmmirror.com`。单独指定的地址优先。基础镜像沿用 Dockerfile 中的镜像名称，Docker 镜像加速由服务器配置。

前端构建包含锁文件引用的 `apps/mobile/patches`。源码目录与部署目录分离时，部署目录必须已有 `.env` 和两份 Compose 文件；只重建 backend、frontend，保留现有数据库及数据卷。源码目录同时用于部署时，保留首次安装的配置初始化及依赖服务启动行为。

## 测试环境

```bash
cd /chj/multica-workspace/multica-next
make selfhost-build \
  SELFHOST_DEPLOY_DIR=/home/ops/.multica/server \
  SELFHOST_MIRROR=cn \
  SELFHOST_BUILD_NETWORK=host
```

构建始终使用当前源码仓库里的 Dockerfile，无须复制源码或修改部署目录中的 Dockerfile。部署读取 `/home/ops/.multica/server/.env`，工作区 Agent、Skill 和流程包发布独立进行。

## 正式环境

```bash
cd /home/ops/multica/multica-next
make selfhost-build SELFHOST_MIRROR=cn SELFHOST_BUILD_NETWORK=host
```

执行前确认当前分支和提交。镜像源与构建网络也可以按服务器网络环境单独指定。
