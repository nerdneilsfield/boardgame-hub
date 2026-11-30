/** Bot 难度档位；与后端 room.seat_config 的 botLevel 一致。 */
export const BOT_LEVELS = [1, 2, 3, 4, 5] as const

export const BOT_LEVEL_LABELS: Record<number, string> = {
  1: "入门",
  2: "简单",
  3: "普通",
  4: "困难",
  5: "大师",
}

/** 未知或缺省的 botLevel（后端允许 1..10）按区间归到最近的档位；缺省视为“简单”。 */
export function botLevelLabel(level?: number): string {
  if (!level || !Number.isFinite(level)) return BOT_LEVEL_LABELS[2]
  if (level <= 1) return BOT_LEVEL_LABELS[1]
  if (level >= 5) return BOT_LEVEL_LABELS[5]
  return BOT_LEVEL_LABELS[level] ?? BOT_LEVEL_LABELS[2]
}
