# PotPlayer 哔哩哔哩弹幕和字幕辅助程序

这是 [BilibiliPotPlayer](https://github.com/LovesAsuna/BilibiliPotPlayer) 的 Windows 64 位辅助程序。它把 B 站直播和点播弹幕交给 PotPlayer 原生渲染，并把点播对白字幕转换为独立的 SRT 轨，不需要第三方转换服务。

## 构建与安装

在 Windows 64 位环境使用 Go 1.23 或更新版本：

```powershell
go test ./...
go vet ./...
go build -trimpath -ldflags "-H windowsgui" -o BilibiliLiveDanmaku.exe .
```

安装 [BilibiliPotPlayer 脚本](https://github.com/LovesAsuna/BilibiliPotPlayer/tree/feat/local-bilibili-subtitle-tracks) 后，把构建出的 `BilibiliLiveDanmaku.exe` 放在 PotPlayer 的 `Extension\Media\PlayParse` 目录，与 `MediaPlayParse - Bilibili.as` 同目录，然后重新打开 PotPlayer。无需设置 `danmaku` 配置。

- **普通视频**：按 **L** 在「【弹幕】」ASS 轨与「【字幕】」SRT 轨之间切换。部分视频要求登录后才返回对白字幕；脚本沿用 B 站账号配置发现字幕轨，但不把 Cookie 交给辅助程序。
- **直播**：打开直播间后，收到新弹幕时会加载 `Bilibili 直播弹幕.ass`。若只显示首批弹幕，勾选 **F5 → 字幕 → 自动重载被修改的字幕**，再打开直播链接。保留字幕显示和字幕动画；**Alt+H** 可切换字幕显示。

## 排查直播弹幕

直播辅助程序出错时，在 `%TEMP%\pot-bili-danmaku-*\errors.log` 记录时间、房间号和失败环节。退出房间后会清理 ASS 文件，错误日志会保留。每个日志最多 64 KiB，写满后从头记录。日志不含 Cookie、订阅令牌、请求 URL 或弹幕正文。

出现问题时，可以保持当前播放，在资源管理器打开 `%TEMP%`，按修改时间查找最近的 `pot-bili-danmaku-*` 目录。没有新弹幕时不会记错。如果收到新弹幕却因轨道长期占满而丢弃，日志会出现 `ASS stalled`，记录弹幕时钟和最早可用的轨道时间。如果 ASS 持续更新但画面没有弹幕，请检查 PotPlayer 的字幕显示和自动重载设置。

播放期间，同一目录的 `info.log` 每 5 秒左右采样一次，播放状态变化时也采样。它记录辅助进程的累计时间、PotPlayer 的缓存位置和长度、最近一次写入 ASS 的时间范围和距今多久，以及收到和因轨道已满而跳过的弹幕数。`cache_pos_ms` 只是缓存相对位置，不是 PotPlayer 实际用来渲染 ASS 的时间；`ass_posted` 只表示已向 PotPlayer 发送挂载请求，不代表已经显示。

`info.log` 达到 64 KiB 后滚动为 `info.log.1`，只保留这两份（合计最多 128 KiB）。退出直播会话时，两份信息日志随 ASS 清除，只留下已有的 `errors.log`。如果遇到「ASS 还在写但画面没弹幕」，请在退出前复制这两份信息日志，并记下当时界面显示的播放进度。

## 实现和限制

- `internal/live` 订阅实时消息，按累计播放时间更新本地 ASS 文件，暂停时不计时，不跟随滚动缓存的相对位置回跳。直播弹幕可在同一行同时滚动：有新弹幕且横向间距足够、后面的弹幕不会追上前面时，即可复用该行。显示范围内所有行都放不下时跳过该条，不积攒延迟。退出房间后清理 ASS 文件。
- `internal/video` 按分 P 的 `cid` 获取弹幕，并从 B 站提供的 JSON 转换对白字幕。点播结果经短时运行的 `127.0.0.1` 接口交给 PotPlayer，不修改音视频流。
- `internal/ass` 复用 ASS 样式、文本转义和渲染逻辑。

点播只覆盖 B 站 XML 接口当前返回的弹幕池，不含完整历史、高级脚本或特效。弹幕过密时会跳过拥挤的轨道；PotPlayer 有时也不会列出特别稀疏的 ASS 轨。
