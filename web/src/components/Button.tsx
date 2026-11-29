import type { ReactNode } from "react"

const variants: Record<string, string> = {
  primary: "bg-blue-600 text-white hover:bg-blue-700 disabled:bg-gray-300",
  danger: "bg-red-600 text-white hover:bg-red-700 disabled:bg-gray-300",
  secondary: "border border-gray-300 bg-white text-gray-800 hover:bg-gray-50 disabled:text-gray-400 disabled:hover:bg-white",
  ghost: "text-gray-600 hover:bg-gray-100 disabled:text-gray-400",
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
      type={type}
      disabled={disabled}
      onClick={onClick}
      className={`inline-flex items-center justify-center gap-1 rounded-md font-medium transition-colors disabled:cursor-not-allowed ${
        size === "sm" ? "px-2.5 py-1 text-xs" : "px-4 py-2 text-sm"
      } ${variants[variant]}`}
    >
      {children}
    </button>
  )
}
