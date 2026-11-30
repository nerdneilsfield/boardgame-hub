import { useEffect, useState } from "react"
import { getVersion, type VersionInfo } from "../net/api"
import { attachSecretAssistListener, recordVersionKnock, useAssist } from "../store/assist"

/** 页脚版本信息：拉取失败时静默隐藏，不阻塞主流程。 */
export function VersionFooter() {
  const [info, setInfo] = useState<VersionInfo | null>(null)
  const assistEnabled = useAssist((s) => s.enabled)
  const disableAssist = useAssist((s) => s.disable)

  useEffect(() => attachSecretAssistListener(), [])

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
    <footer
      data-testid="version-footer"
      data-surface="footer"
      title={title}
      className="mt-8 border-t border-gray-200/80 bg-white/60 backdrop-blur-sm"
    >
      <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-center gap-2 px-4 py-3 text-xs text-gray-500">
        <span className="font-medium tracking-wide text-gray-600">boardgame-hub</span>
        <span className="inline-flex flex-wrap items-center gap-2" onClick={() => recordVersionKnock()}>
          <span className="rounded-md border border-gray-200 bg-white px-1.5 py-0.5 font-mono text-[11px] text-gray-700 shadow-xs">
            {info.version}
          </span>
          <span className="rounded-md border border-gray-200 bg-white px-1.5 py-0.5 font-mono text-[11px] text-gray-700 shadow-xs">{shortCommit}</span>
          <span>{info.builtAt}</span>
        </span>
        <span className="text-gray-400">·</span>
        <span className="font-mono text-[11px]">{info.goVersion || "unknown"}</span>
        {assistEnabled && (
          <button type="button" aria-label="关闭辅助" onClick={() => disableAssist()} className="-m-1.5 p-1.5">
            <span className="block h-1.5 w-1.5 rounded-full bg-emerald-400/80 shadow-[0_0_6px_rgba(52,211,153,0.7)]" />
          </button>
        )}
      </div>
    </footer>
  )
}
