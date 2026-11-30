import { usePrefs } from "../store/prefs"

export type SoundKind =
  | "chess_move"
  | "chess_capture"
  | "chess_check"
  | "xiangqi_move"
  | "xiangqi_capture"
  | "xiangqi_check"
  | "card_select"
  | "card_play"
  | "card_pass"
  | "card_bomb"
  | "turn_notify"
  | "game_start"
  | "game_win"
  | "game_lose"
  | "game_draw"

let ctx: AudioContext | null = null

/** 惰性创建单例 AudioContext；失败时返回 null，调用方直接静默跳过。 */
function context(): AudioContext | null {
  if (ctx) return ctx
  try {
    const Ctor = window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
    if (!Ctor) return null
    ctx = new Ctor()
  } catch {
    ctx = null
  }
  return ctx
}

/** 浏览器要求首次用户手势后才能出声；每次播放都尝试恢复一次。 */
function resumableContext(): AudioContext | null {
  const ac = context()
  if (!ac) return null
  try {
    if (ac.state === "suspended") void ac.resume()
  } catch {
    return null
  }
  return ac
}

interface Voice {
  freq: number
  /** 相对播放起点的秒数。 */
  at?: number
  duration: number
  type?: OscillatorType
  gain?: number
  /** 频率滑向的目标；省略表示不滑音。 */
  glide?: number
  /** 是否作为轻柔的衰减声（true 时使用指数尾音）。 */
  decay?: boolean
}

interface Noise {
  at?: number
  duration: number
  /** 滤波后的噪声音量。 */
  gain?: number
  /** 滤波器类型与截止频率。 */
  filter?: BiquadFilterType
  cutoff?: number
  /** 截止频率滑向的目标。 */
  sweep?: number
}

interface Recipe {
  voices: Voice[]
  noise?: Noise
}

const RECIPES: Record<SoundKind, Recipe> = {
  // 木质落子轻头 + 210Hz 温暖闷响。
  chess_move: {
    voices: [{ freq: 210, duration: 0.065, gain: 0.5, decay: true }],
    noise: { duration: 0.03, gain: 0.32, filter: "bandpass", cutoff: 900 },
  },
  // 更扎实的双瞬态木拍。
  chess_capture: {
    voices: [
      { freq: 190, duration: 0.11, gain: 0.55, decay: true },
      { freq: 150, at: 0.02, duration: 0.09, gain: 0.4, decay: true },
    ],
    noise: { duration: 0.055, gain: 0.5, filter: "bandpass", cutoff: 1400 },
  },
  // 清脆上扬的两音提示（587 -> 880）。
  chess_check: {
    voices: [
      { freq: 587, duration: 0.1, type: "triangle", gain: 0.36, decay: true },
      { freq: 880, at: 0.11, duration: 0.15, type: "triangle", gain: 0.32, decay: true },
    ],
  },
  // 沉稳厚重的木质棋子落盘（165Hz 主体 + 清脆木敲）。
  xiangqi_move: {
    voices: [
      { freq: 165, duration: 0.08, gain: 0.6, decay: true },
      { freq: 320, at: 0.004, duration: 0.03, type: "triangle", gain: 0.28, decay: true },
    ],
    noise: { duration: 0.035, gain: 0.42, filter: "bandpass", cutoff: 700 },
  },
  // 沉甸甸的双重木砸。
  xiangqi_capture: {
    voices: [
      { freq: 150, duration: 0.13, gain: 0.62, decay: true },
      { freq: 110, at: 0.03, duration: 0.1, gain: 0.45, decay: true },
    ],
    noise: { duration: 0.07, gain: 0.55, filter: "bandpass", cutoff: 1100 },
  },
  // 中国象棋将军：同样用清脆上扬的两音提示。
  xiangqi_check: {
    voices: [
      { freq: 587, duration: 0.1, type: "triangle", gain: 0.36, decay: true },
      { freq: 880, at: 0.11, duration: 0.15, type: "triangle", gain: 0.32, decay: true },
    ],
  },
  // 纸牌轻挑。
  card_select: {
    voices: [{ freq: 720, duration: 0.025, type: "triangle", gain: 0.27, decay: true }],
    noise: { duration: 0.016, gain: 0.24, filter: "highpass", cutoff: 2600 },
  },
  // 纸牌拍在绒布上；多张时由调用方叠加 count 次错位。
  card_play: {
    voices: [{ freq: 520, duration: 0.045, type: "triangle", gain: 0.3, decay: true }],
    noise: { duration: 0.05, gain: 0.4, filter: "bandpass", cutoff: 1800 },
  },
  // 低柔的两声轻叹（330 -> 247）。
  card_pass: {
    voices: [
      { freq: 330, duration: 0.09, type: "sine", gain: 0.24, decay: true },
      { freq: 247, at: 0.09, duration: 0.09, type: "sine", gain: 0.22, decay: true },
    ],
  },
  // 低频冲击 + 噪声爆裂 + 明亮上行三和音。
  card_bomb: {
    voices: [
      { freq: 125, duration: 0.18, gain: 0.6, glide: 42, decay: true },
      { freq: 480, at: 0.06, duration: 0.16, type: "triangle", gain: 0.3, decay: true },
      { freq: 640, at: 0.11, duration: 0.16, type: "triangle", gain: 0.3, decay: true },
      { freq: 880, at: 0.16, duration: 0.28, type: "triangle", gain: 0.32, decay: true },
    ],
    noise: { at: 0.02, duration: 0.3, gain: 0.6, filter: "bandpass", cutoff: 300, sweep: 2400 },
  },
  // 极轻的一声铃响。
  turn_notify: {
    voices: [{ freq: 660, duration: 0.12, type: "sine", gain: 0.18, decay: true }],
  },
  // 欢快上行两音（523 -> 784）。
  game_start: {
    voices: [
      { freq: 523, duration: 0.13, type: "triangle", gain: 0.34, decay: true },
      { freq: 784, at: 0.13, duration: 0.2, type: "triangle", gain: 0.36, decay: true },
    ],
  },
  // 明亮大三和弦琶音。
  game_win: {
    voices: [
      { freq: 523, duration: 0.12, type: "triangle", gain: 0.32, decay: true },
      { freq: 659, at: 0.1, duration: 0.12, type: "triangle", gain: 0.32, decay: true },
      { freq: 784, at: 0.2, duration: 0.14, type: "triangle", gain: 0.34, decay: true },
      { freq: 1046, at: 0.31, duration: 0.3, type: "triangle", gain: 0.36, decay: true },
    ],
  },
  // 轻柔下行终止（440 -> 349 -> 293）。
  game_lose: {
    voices: [
      { freq: 440, duration: 0.13, type: "sine", gain: 0.26, decay: true },
      { freq: 349, at: 0.13, duration: 0.16, type: "sine", gain: 0.25, decay: true },
      { freq: 293, at: 0.28, duration: 0.24, type: "sine", gain: 0.24, decay: true },
    ],
  },
  // 温暖的中性和弦，柔和衰减。
  game_draw: {
    voices: [
      { freq: 587, duration: 0.34, type: "sine", gain: 0.24, decay: true },
      { freq: 880, duration: 0.34, type: "sine", gain: 0.2, decay: true },
    ],
  },
}

function scheduleVoice(ac: AudioContext, out: GainNode, voice: Voice, start: number): void {
  const osc = ac.createOscillator()
  const gain = ac.createGain()
  const at = start + (voice.at ?? 0)
  osc.type = voice.type ?? "sine"
  osc.frequency.setValueAtTime(voice.freq, at)
  if (voice.glide !== undefined) {
    osc.frequency.exponentialRampToValueAtTime(Math.max(1, voice.glide), at + voice.duration)
  }
  const peak = Math.max(0.0001, voice.gain ?? 0.3)
  gain.gain.setValueAtTime(0.0001, at)
  gain.gain.exponentialRampToValueAtTime(peak, at + 0.004)
  if (voice.decay) {
    gain.gain.exponentialRampToValueAtTime(0.0001, at + voice.duration)
  } else {
    gain.gain.setValueAtTime(peak, at + voice.duration - 0.01)
    gain.gain.linearRampToValueAtTime(0.0001, at + voice.duration)
  }
  osc.connect(gain)
  gain.connect(out)
  osc.start(at)
  osc.stop(at + voice.duration + 0.02)
}

function scheduleNoise(ac: AudioContext, out: GainNode, noise: Noise, start: number): void {
  const at = start + (noise.at ?? 0)
  const frames = Math.max(1, Math.floor(ac.sampleRate * noise.duration))
  const buffer = ac.createBuffer(1, frames, ac.sampleRate)
  const data = buffer.getChannelData(0)
  for (let i = 0; i < frames; i++) data[i] = (Math.random() * 2 - 1) * (1 - i / frames)
  const source = ac.createBufferSource()
  source.buffer = buffer
  const filter = ac.createBiquadFilter()
  filter.type = noise.filter ?? "bandpass"
  filter.frequency.setValueAtTime(noise.cutoff ?? 1200, at)
  if (noise.sweep !== undefined) {
    filter.frequency.exponentialRampToValueAtTime(Math.max(1, noise.sweep), at + noise.duration)
  }
  const gain = ac.createGain()
  const peak = Math.max(0.0001, noise.gain ?? 0.4)
  gain.gain.setValueAtTime(peak, at)
  gain.gain.exponentialRampToValueAtTime(0.0001, at + noise.duration)
  source.connect(filter)
  filter.connect(gain)
  gain.connect(out)
  source.start(at)
  source.stop(at + noise.duration + 0.02)
}

function playRecipe(recipe: Recipe, volume: number, delaySeconds = 0): void {
  const audio = resumableContext()
  if (!audio) return
  try {
    const out = audio.createGain()
    out.gain.value = Math.min(1, Math.max(0, volume))
    out.connect(audio.destination)
    const start = audio.currentTime + 0.01 + delaySeconds
    for (const voice of recipe.voices) scheduleVoice(audio, out, voice, start)
    if (recipe.noise) scheduleNoise(audio, out, recipe.noise, start)
  } catch {
    // 任何 Audio 调度异常都不应冒泡到 UI。
  }
}

/** 播放一次音效；关闭音效或环境不支持时静默返回。 */
export function playSound(kind: SoundKind, opts?: { count?: number }): void {
  const { soundEnabled, volume } = usePrefs.getState()
  if (!soundEnabled || volume <= 0) return
  if (kind === "card_play" && opts?.count && opts.count > 1) {
    const count = Math.min(5, Math.max(1, Math.floor(opts.count)))
    for (let i = 0; i < count; i++) playRecipe(RECIPES.card_play, volume, i * 0.028)
    return
  }
  playRecipe(RECIPES[kind], volume)
}
