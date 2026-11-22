<template>
  <span ref="wrapEl" class="cct" @mouseenter="onWrapEnter" @mouseleave="onWrapLeave">
    <button
      ref="btnEl"
      type="button"
      class="cct-trigger"
      :class="{ 'is-active': open }"
      :aria-expanded="open"
      aria-label="查看本图概念说明"
      @focus="focused = true"
      @blur="onBlur"
      @keydown.esc="onEsc"
    >
      <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
        <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.2" />
        <path d="M8 7.1v4" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
        <circle cx="8" cy="4.7" r="0.95" fill="currentColor" />
      </svg>
    </button>
    <!-- 挂到 body 并固定定位：脱离卡片层叠上下文与 .main-content 的滚动裁剪，
         否则后续卡片的图标会盖到本浮层上（同 z-index 时 DOM 靠后者在上）。 -->
    <Teleport to="body">
      <div
        v-if="open"
        ref="popEl"
        class="cct-pop"
        :class="{ 'is-up': dropUp, 'is-placed': placed }"
        :style="popStyle"
        role="tooltip"
        @mouseenter="overPop = true"
        @mouseleave="onPopLeave"
      >
        <div class="cct-panel">
          <div v-if="title" class="cct-title">{{ title }}</div>
          <div v-for="c in concepts" :key="c.term" class="cct-row">
            <div class="cct-term">{{ c.term }}</div>
            <div class="cct-desc">{{ c.desc }}</div>
          </div>
          <div v-if="note" class="cct-note">{{ note }}</div>
        </div>
      </div>
    </Teleport>
  </span>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'

/** 一条概念说明：term 为术语，desc 为这张图里它的具体含义 */
export interface ChartConcept {
  term: string
  desc: string
}

defineProps<{
  title?: string
  concepts: ChartConcept[]
  note?: string
}>()

// hover 显示；点击后按钮获得焦点，浮层保持展开，点击别处失焦即关闭（触屏也可用）。
const wrapEl = ref<HTMLElement | null>(null)
const btnEl = ref<HTMLButtonElement | null>(null)
const popEl = ref<HTMLElement | null>(null)
const hovered = ref(false)
const focused = ref(false)
const overPop = ref(false)
const open = computed(() => hovered.value || focused.value || overPop.value)

const placed = ref(false)
const dropUp = ref(false)
const popStyle = ref<Record<string, string>>({ left: '0px', top: '0px', width: '360px' })
const MAX_W = 360

/** 按触发按钮的视口位置定位浮层；下方空间不足时向上展开，左右做边界钳制。 */
function place() {
  const btn = btnEl.value
  const pop = popEl.value
  if (!btn || !pop) return
  const r = btn.getBoundingClientRect()
  const w = Math.min(MAX_W, window.innerWidth - 32)
  const h = pop.offsetHeight // 含 8px 悬停桥接 padding
  const below = window.innerHeight - r.bottom
  dropUp.value = below < h && r.top > below
  const left = Math.max(16, Math.min(r.left - 8, window.innerWidth - w - 16))
  const top = dropUp.value ? r.top - h : r.bottom
  popStyle.value = {
    left: `${Math.round(left)}px`,
    top: `${Math.round(top)}px`,
    width: `${w}px`,
  }
  placed.value = true
}

// flush:'post' 保证浮层已渲染、可测量高度后再定位；滚动/缩放时跟随按钮重算。
watch(open, (v) => {
  if (v) {
    place()
    window.addEventListener('scroll', place, true)
    window.addEventListener('resize', place)
  } else {
    placed.value = false
    window.removeEventListener('scroll', place, true)
    window.removeEventListener('resize', place)
  }
}, { flush: 'post' })
onBeforeUnmount(() => {
  window.removeEventListener('scroll', place, true)
  window.removeEventListener('resize', place)
})

const inside = (el: HTMLElement | null, node: EventTarget | null) =>
  !!el && !!node && node instanceof Node && el.contains(node)

// 按钮与浮层之间隔着 8px 的透明 padding：用 relatedTarget 判断是否只在两者间移动，
// 避免鼠标跨过间隙或移入浮层时浮层闪退。
function onWrapEnter() { hovered.value = true; overPop.value = false }
function onWrapLeave(e: MouseEvent) {
  if (inside(popEl.value, e.relatedTarget)) return
  hovered.value = false
  overPop.value = false
}
function onPopLeave(e: MouseEvent) {
  if (inside(wrapEl.value, e.relatedTarget)) return
  overPop.value = false
  hovered.value = false
}
function onBlur(e: FocusEvent) {
  if (inside(popEl.value, e.relatedTarget) || overPop.value) return
  focused.value = false
}
function onEsc(e: KeyboardEvent) {
  ;(e.currentTarget as HTMLElement).blur()
  hovered.value = false
  overPop.value = false
}
</script>

<style scoped>
.cct {
  display: inline-flex;
  align-items: center;
  vertical-align: middle;
  margin-left: 6px;
}
.cct-trigger {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  padding: 0;
  border: none;
  background: transparent;
  color: #a8abb3;
  cursor: help;
}
.cct-trigger:hover,
.cct-trigger:focus-visible,
.cct-trigger.is-active {
  color: #1677ff;
  outline: none;
}
/* z-index 需高于 ECharts tooltip 的 9999999；定位前先隐藏，避免左上角闪一帧 */
.cct-pop {
  position: fixed;
  z-index: 10000000;
  padding-top: 8px;
  opacity: 0;
  white-space: normal;
  font-weight: 400;
  line-height: 1.6;
  text-align: left;
}
.cct-pop.is-up { padding-top: 0; padding-bottom: 8px; }
.cct-pop.is-placed { opacity: 1; }
.cct-panel {
  max-height: min(62vh, 380px);
  overflow-y: auto;
  padding: 12px 14px;
  background: #fff;
  border: 1px solid #e3e6ec;
  border-radius: 8px;
  box-shadow: 0 6px 20px rgba(20, 30, 55, .12);
  color: #555;
  font-size: 12px;
}
.cct-title {
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: #1a1a2e;
}
.cct-row { margin-bottom: 7px; }
.cct-term { font-weight: 600; color: #1677ff; }
.cct-desc { color: #555; }
.cct-note {
  margin-top: 9px;
  padding-top: 8px;
  border-top: 1px dashed #eee;
  font-size: 11px;
  color: #999;
}
</style>
