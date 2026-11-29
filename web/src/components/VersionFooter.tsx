import { useEffect, useState } from "react"
import { getVersion, type VersionInfo } from "../net/api"

/** 页脚版本信息：拉取失败时静默隐藏，不阻塞主流程。 */
export function VersionFooter() {
  const [info, setInfo] = useState<VersionInfo | null>(null)

  useEffect(() => {
    let cancelled = false
    getVersion()
      .then((v) => {
        if (!cancelled && v && typeof v.version === "string") setInfo(v)
      })
      .catch(() => {
        // 端点不存在或网络失败：不展示即可
      })
    return () => {
      cancelled = true
    }
  }, [])

  if (!info) return null
  const shortCommit = info.commit ? info.commit.slice(0, 7) : "none"
  const title = `commit ${info.commit || "none"}\ngo ${info.goVersion || "unknown"}`
  return (
    <footer data-testid="version-footer" className="mx-auto mt-8 max-w-6xl px-4 pb-4 text-center text-xs text-gray-400" title={title}>
      boardgame-hub {info.version} · {shortCommit} · {info.builtAt}
    </footer>
  )
}
