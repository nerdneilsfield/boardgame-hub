import type { ReactNode } from "react"

const variants: Record<string, string> = {
  primary:
    "bg-gradient-to-b from-amber-500 to-amber-700 text-white shadow-sm shadow-amber-900/25 ring-1 ring-inset ring-white/25 hover:from-amber-400 hover:to-amber-600 disabled:from-gray-300 disabled:to-gray-300 disabled:shadow-none disabled:ring-0",
  danger:
    "bg-gradient-to-b from-rose-500 to-rose-700 text-white shadow-sm shadow-rose-900/25 ring-1 ring-inset ring-white/20 hover:from-rose-400 hover:to-rose-600 disabled:from-gray-300 disabled:to-gray-300 disabled:shadow-none disabled:ring-0",
  secondary:
    "border border-gray-300/90 bg-white/90 text-gray-800 shadow-xs hover:border-amber-400/70 hover:bg-amber-50/70 disabled:text-gray-400 disabled:hover:bg-white/90 disabled:hover:border-gray-300/90",
  // 暗色标题栏（大厅 / 学习中心）上的次级按钮：半透明描边，主题切换下保持可读。
  onDark:
    "border border-white/25 bg-white/10 text-amber-50 shadow-xs backdrop-blur-sm hover:border-amber-300/80 hover:bg-white/20 disabled:border-white/10 disabled:bg-white/5 disabled:text-white/35",
  ghost: "text-gray-600 hover:bg-black/5 hover:text-gray-900 disabled:text-gray-400 disabled:hover:bg-transparent",
}

type Variant = keyof typeof variants

interface ButtonProps {
  variant?: Variant
  size?: "sm" | "md"
  type?: "button" | "submit"
  disabled?: boolean
  onClick?: () => void
  children: ReactNode
}

export function Button({ variant = "primary", size = "md", type = "button", disabled, onClick, children }: ButtonProps) {
  return (
    <button
      data-variant={variant}
      type={type}
      disabled={disabled}
      onClick={onClick}
      className={`inline-flex items-center justify-center gap-1 rounded-md font-medium transition-all duration-150 active:scale-[0.98] disabled:cursor-not-allowed disabled:active:scale-100 ${
        size === "sm" ? "px-2.5 py-1 text-xs" : "px-4 py-2 text-sm"
      } ${variants[variant]}`}
    >
      {children}
    </button>
  )
}
