<script setup lang="ts">
import { computed } from 'vue';

let uidSeq = 0;

const props = withDefaults(
  defineProps<{
    name: string;
    avatar?: string;
    isDefault?: boolean;
    busy?: boolean;
    piRunning?: boolean;
    showStatus?: boolean;
    showStar?: boolean;
    size?: 'xs' | 'sm' | 'md' | 'lg' | 'xl';
  }>(),
  {
    avatar: 'kiko',
    isDefault: false,
    busy: false,
    piRunning: false,
    showStatus: false,
    showStar: false,
    size: 'md',
  },
);

const uid = `kbav-${++uidSeq}`;

type BlobShape =
  | 'kiko-brand'
  | 'kiko-mint'
  | 'circle'
  | 'pill'
  | 'drop'
  | 'hex'
  | 'star5'
  | 'clover4'
  | 'flower6'
  | 'squircle'
  | 'triangle';

interface CharacterSpec {
  shape: BlobShape;
  fill: string;
  eyeColor: string;
  isWhite?: boolean;
  eyeShiftX?: number;
  eyeShiftY?: number;
  eyeTilt?: number;
}

const PRESET_MAP: Record<string, CharacterSpec> = {
  kiko: {
    shape: 'kiko-brand',
    fill: '#28CB95',
    eyeColor: '#101312',
  },
  'kiko-mint': {
    shape: 'kiko-mint',
    fill: '#27CC96',
    eyeColor: '#101312',
    eyeShiftX: 3.4,
    eyeShiftY: -2.4,
    eyeTilt: -18,
  },
  'cn-v2-01': {
    shape: 'pill',
    fill: '#FF6B1A',
    eyeColor: '#16110E',
    eyeShiftX: 2.5,
    eyeShiftY: -1.5,
    eyeTilt: -14,
  },
  'cn-v2-02': {
    shape: 'drop',
    fill: '#1CC8A4',
    eyeColor: '#0E1916',
    eyeShiftX: 2.2,
    eyeShiftY: 0.5,
    eyeTilt: -18,
  },
  'cn-v2-03': {
    shape: 'hex',
    fill: '#9A6BFF',
    eyeColor: '#15101F',
    eyeShiftX: 1.8,
    eyeShiftY: -0.6,
    eyeTilt: -16,
  },
  'cn-v2-04': {
    shape: 'star5',
    fill: '#82858D',
    eyeColor: '#141416',
    eyeShiftX: 1.4,
    eyeShiftY: -0.2,
    eyeTilt: -12,
  },
  'cn-v2-05': {
    shape: 'circle',
    fill: '#FF2E4C',
    eyeColor: '#1A0B0E',
    eyeShiftX: 3.5,
    eyeShiftY: -2.2,
    eyeTilt: -22,
  },
  'cn-v2-06': {
    shape: 'clover4',
    fill: '#FF7518',
    eyeColor: '#1A100A',
    eyeShiftX: 1.5,
    eyeShiftY: -0.5,
    eyeTilt: -14,
  },
  'cn-v2-07': {
    shape: 'flower6',
    fill: '#FF3654',
    eyeColor: '#1A0A0D',
    eyeShiftX: 1.5,
    eyeShiftY: -0.4,
    eyeTilt: -16,
  },
  'cn-v2-08': {
    shape: 'clover4',
    fill: '#84868E',
    eyeColor: '#141416',
    eyeShiftX: 1.8,
    eyeShiftY: -0.5,
    eyeTilt: -12,
  },
  'cn-v2-09': {
    shape: 'clover4',
    fill: '#2E93FF',
    eyeColor: '#0B1624',
    eyeShiftX: 1.6,
    eyeShiftY: -0.6,
    eyeTilt: -15,
  },
  'cn-v2-10': {
    shape: 'pill',
    fill: '#FF334B',
    eyeColor: '#1C0A0D',
    eyeShiftX: 2.5,
    eyeShiftY: -1.4,
    eyeTilt: -14,
  },
  'cn-v2-11': {
    shape: 'squircle',
    fill: '#18C8A5',
    eyeColor: '#0B1A17',
    eyeShiftX: 1.8,
    eyeShiftY: -0.8,
    eyeTilt: -18,
  },
  'cn-v2-12': {
    shape: 'triangle',
    fill: '#FF2D49',
    eyeColor: '#1C0A0D',
    eyeShiftX: 1.2,
    eyeShiftY: 2.2,
    eyeTilt: -16,
  },
};

const FALLBACK_KEYS = Object.keys(PRESET_MAP).filter((k) => k !== 'kiko' && k !== 'kiko-mint');

const spec = computed<CharacterSpec>(() => {
  if (props.isDefault && (!props.avatar || props.avatar === 'kiko')) {
    return PRESET_MAP.kiko!;
  }
  if (props.avatar && PRESET_MAP[props.avatar]) {
    return PRESET_MAP[props.avatar]!;
  }
  // Deterministic vibrant preset derived from name hash
  let h = 0;
  for (const ch of props.name || 'Bot') {
    h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  }
  const key = FALLBACK_KEYS[h % FALLBACK_KEYS.length] || 'cn-v2-01';
  return PRESET_MAP[key]!;
});

const isSmallOptical = computed(() => props.size === 'xs');

const eyeTransform = computed(() => {
  const tx = spec.value.eyeShiftX ?? 2;
  const ty = spec.value.eyeShiftY ?? -1;
  const rot = spec.value.eyeTilt ?? -16;
  return `translate(${24 + tx}, ${24 + ty}) rotate(${rot})`;
});
</script>

<template>
  <span
    class="gb-av-wrap"
    :class="[`gb-av--${size}`, { 'is-busy': busy, 'is-white': spec.isWhite }]"
    :title="name"
  >
    <!-- Evolved KikoBot Dual-Companion Brand Mark (Mint-Emerald Kiko + Adaptive Companion) -->
    <svg
      v-if="spec.shape === 'kiko-brand'"
      :viewBox="isSmallOptical ? '90 88 342 342' : '85 80 352 352'"
      class="gb-av-svg gb-av-kiko"
      aria-hidden="true"
    >
      <defs>
        <linearGradient :id="`${uid}-mh`" x1="154" y1="112" x2="262" y2="234" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#45E3B0" />
          <stop offset="56%" stop-color="#2AD09A" />
          <stop offset="100%" stop-color="#1FBF8B" />
        </linearGradient>
        <linearGradient :id="`${uid}-mb`" x1="106" y1="238" x2="326" y2="408" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#3FDAA7" />
          <stop offset="56%" stop-color="#28CB95" />
          <stop offset="100%" stop-color="#1CB884" />
        </linearGradient>
        <linearGradient :id="`${uid}-mf`" x1="238" y1="264" x2="326" y2="402" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#1FB584" />
          <stop offset="58%" stop-color="#159C70" />
          <stop offset="100%" stop-color="#108860" />
        </linearGradient>
        <linearGradient :id="`${uid}-ch`" x1="298" y1="122" x2="394" y2="226" gradientUnits="userSpaceOnUse">
          <stop offset="0%" class="kb-comp-h0" />
          <stop offset="100%" class="kb-comp-h1" />
        </linearGradient>
        <linearGradient :id="`${uid}-cb`" x1="296" y1="232" x2="418" y2="402" gradientUnits="userSpaceOnUse">
          <stop offset="0%" class="kb-comp-b0" />
          <stop offset="100%" class="kb-comp-b1" />
        </linearGradient>
        <clipPath :id="`${uid}-mc`">
          <path d="M100 322 C100 267 137 231 184 226 C225 222 258 238 291 263 C330 293 351 339 353 396 C329 382 304 375 277 375 C250 375 229 385 206 393 C190 398 172 398 151 398 H135 C115 398 100 383 100 363 Z" />
        </clipPath>
        <mask :id="`${uid}-sep`" maskUnits="userSpaceOnUse" x="80" y="210" width="360" height="210">
          <rect x="80" y="210" width="360" height="210" fill="#FFFFFF" />
          <path
            d="M293 248 C332 281 355 330 358 400"
            fill="none"
            stroke="#000000"
            :stroke-width="isSmallOptical ? 20 : 15"
            stroke-linecap="round"
          />
        </mask>
      </defs>

      <!-- Right Companion Head -->
      <circle cx="342" cy="176" r="49" :fill="`url(#${uid}-ch)`" />

      <!-- Left Front Kiko Mint Head with GrokBot Expressive Tilted Pill Eyes -->
      <circle cx="206" cy="168" r="56" :fill="`url(#${uid}-mh)`" />
      <g transform="translate(214 163) rotate(-17)" class="gb-av-eyes">
        <rect
          :x="isSmallOptical ? -22.5 : -20.5"
          :y="isSmallOptical ? -20 : -17.5"
          :width="isSmallOptical ? 17.5 : 15"
          :height="isSmallOptical ? 39 : 34"
          :rx="isSmallOptical ? 8.75 : 7.5"
          fill="#101312"
        />
        <rect
          :x="isSmallOptical ? 6 : 5.5"
          :y="isSmallOptical ? -17.5 : -15.5"
          :width="isSmallOptical ? 15.5 : 13.5"
          :height="isSmallOptical ? 34.5 : 30"
          :rx="isSmallOptical ? 7.75 : 6.75"
          fill="#101312"
        />
      </g>

      <!-- Signature Sweeping Dual Bodies with Curved Arc Separation & Emerald Fold -->
      <g :mask="`url(#${uid}-sep)`">
        <path
          d="M295 246 C317 232 339 227 362 229 C401 232 422 267 422 319 V363 C422 383 407 397 387 397 H353 C352 341 333 289 295 246 Z"
          :fill="`url(#${uid}-cb)`"
        />
        <path
          d="M100 322 C100 267 137 231 184 226 C225 222 258 238 291 263 C330 293 351 339 353 396 C329 382 304 375 277 375 C250 375 229 385 206 393 C190 398 172 398 151 398 H135 C115 398 100 383 100 363 Z"
          :fill="`url(#${uid}-mb)`"
        />
        <g :clip-path="`url(#${uid}-mc)`">
          <path
            d="M290 256 C326 286 347 329 352 379 L353 397 C329 382 304 375 277 375 C253 375 232 384 214 392 C219 348 238 302 267 273 C274 266 282 261 290 256 Z"
            :fill="`url(#${uid}-mf)`"
            opacity="0.95"
          />
        </g>
      </g>
    </svg>

    <!-- Evolved Single Kiko Mint Mascot (matches kiko-assistant-idle.svg) -->
    <svg
      v-else-if="spec.shape === 'kiko-mint'"
      viewBox="0 0 48 48"
      class="gb-av-svg"
      aria-hidden="true"
    >
      <defs>
        <linearGradient :id="`${uid}-km`" x1="10" y1="6" x2="38" y2="42" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#48E5B3" />
          <stop offset="54%" stop-color="#27CC96" />
          <stop offset="100%" stop-color="#15A678" />
        </linearGradient>
        <linearGradient :id="`${uid}-ks`" x1="24" y1="6" x2="24" y2="26" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#FFFFFF" stop-opacity="0.24" />
          <stop offset="100%" stop-color="#FFFFFF" stop-opacity="0" />
        </linearGradient>
      </defs>
      <path
        d="M24 5.5 C35 5.5 42.5 12.6 42.5 24 C42.5 35.4 35 42.5 24 42.5 C13 42.5 5.5 35.4 5.5 24 C5.5 12.6 13 5.5 24 5.5 Z"
        transform="rotate(-7 24 24)"
        :fill="`url(#${uid}-km)`"
        class="gb-av-shape"
      />
      <path
        d="M24 5.5 C35 5.5 42.5 12.6 42.5 24 C42.5 35.4 35 42.5 24 42.5 C13 42.5 5.5 35.4 5.5 24 C5.5 12.6 13 5.5 24 5.5 Z"
        transform="rotate(-7 24 24)"
        :fill="`url(#${uid}-ks)`"
      />
      <g :transform="eyeTransform" class="gb-av-eyes">
        <rect x="-5.4" y="-4.5" width="3.9" height="8.8" rx="1.95" fill="#101312" />
        <rect x="2.1" y="-4.1" width="3.4" height="7.8" rx="1.7" fill="#101312" />
      </g>
    </svg>

    <svg v-else viewBox="0 0 48 48" class="gb-av-svg" aria-hidden="true">
      <!-- Shape silhouette -->
      <circle
        v-if="spec.shape === 'circle'"
        cx="24"
        cy="24"
        r="20"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <rect
        v-else-if="spec.shape === 'pill'"
        x="4"
        y="11"
        width="40"
        height="26"
        rx="13"
        transform="rotate(-14 24 24)"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <path
        v-else-if="spec.shape === 'drop'"
        d="M17 6 C29 6 42 17 42 29 C42 38 34 44 24 44 C13 44 7 36 7 26 C7 14 10 6 17 6 Z"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <path
        v-else-if="spec.shape === 'hex'"
        d="M21 5.5 C23 4.4 25 4.4 27 5.5 L39.5 12.7 C41.5 13.8 42.5 15.6 42.5 17.9 L42.5 30.1 C42.5 32.4 41.5 34.2 39.5 35.3 L27 42.5 C25 43.6 23 43.6 21 42.5 L8.5 35.3 C6.5 34.2 5.5 32.4 5.5 30.1 L5.5 17.9 C5.5 15.6 6.5 13.8 8.5 12.7 Z"
        transform="rotate(-10 24 24)"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <path
        v-else-if="spec.shape === 'star5'"
        d="M24 4.5 C26.6 4.5 27.9 11.4 30.2 12.8 C32.5 14.2 39.2 11.7 40.9 13.8 C42.6 15.9 37.9 21 38.4 23.6 C38.9 26.2 43.9 30.6 42.5 32.9 C41.1 35.2 34.4 33.8 32.2 35.5 C30 37.2 28.4 43.6 25.7 43.6 C23 43.6 20.6 37.4 18.1 36.1 C15.6 34.8 9.2 36.9 7.5 34.8 C5.8 32.7 10.2 27.6 9.9 24.9 C9.6 22.2 4.5 17.9 5.9 15.5 C7.3 13.1 13.9 14.6 16.2 12.9 C18.5 11.2 21.4 4.5 24 4.5 Z"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <path
        v-else-if="spec.shape === 'clover4'"
        d="M24 4 C29.5 4 31.8 11.6 34.1 13.9 C36.4 16.2 44 18.5 44 24 C44 29.5 36.4 31.8 34.1 34.1 C31.8 36.4 29.5 44 24 44 C18.5 44 16.2 36.4 13.9 34.1 C11.6 31.8 4 29.5 4 24 C4 18.5 11.6 16.2 13.9 13.9 C16.2 11.6 18.5 4 24 4 Z"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <path
        v-else-if="spec.shape === 'flower6'"
        d="M24 4.5 C28 4.5 30 9.6 33.5 10.7 C37 11.8 41.8 9.8 43.2 13.4 C44.6 17 40.5 20.6 40.8 24 C41.1 27.4 44.6 31 43.2 34.6 C41.8 38.2 37 36.2 33.5 37.3 C30 38.4 28 43.5 24 43.5 C20 43.5 18 38.4 14.5 37.3 C11 36.2 6.2 38.2 4.8 34.6 C3.4 31 6.9 27.4 7.2 24 C7.5 20.6 3.4 17 4.8 13.4 C6.2 9.8 11 11.8 14.5 10.7 C18 9.6 20 4.5 24 4.5 Z"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <rect
        v-else-if="spec.shape === 'squircle'"
        x="8"
        y="8"
        width="32"
        height="32"
        rx="10"
        transform="rotate(-18 24 24)"
        :fill="spec.fill"
        class="gb-av-shape"
      />
      <path
        v-else
        d="M20.2 8.2 C22.4 4.6 26.8 4.6 29 8.2 L41.8 29.8 C44 33.5 41.6 38.5 37.2 39 L12.2 41 C7.8 41.3 4.8 36.7 7 32.8 Z"
        transform="rotate(-8 24 24)"
        :fill="spec.fill"
        class="gb-av-shape"
      />

      <!-- Expressive tilted dark pill eyes (Grok Bot signature character eyes) -->
      <g :transform="eyeTransform" class="gb-av-eyes">
        <rect x="-6.4" y="-4.6" width="4.4" height="9.2" rx="2.2" :fill="spec.eyeColor" />
        <rect x="2.6" y="-4.2" width="4" height="8.4" rx="2" :fill="spec.eyeColor" />
      </g>
    </svg>

    <!-- Primary / Pinned Bot Golden Star Badge (exact match to Grok Bot pinned tile) -->
    <span v-if="showStar" class="gb-star-badge" aria-hidden="true">
      <svg viewBox="0 0 16 16" fill="#FFFFFF">
        <path
          d="M8 1.9l1.82 3.69 4.07.59-2.95 2.87.7 4.05L8 11.18l-3.64 1.92.7-4.05L2.11 6.18l4.07-.59L8 1.9Z"
        />
      </svg>
    </span>

    <!-- Subtle Status Dot when explicitly requested (e.g. inside inspector / compact mode) -->
    <span
      v-else-if="showStatus && (busy || piRunning)"
      class="gb-status-dot"
      :class="{ 'is-busy': busy, 'is-online': !busy && piRunning }"
    />
  </span>
</template>

<style scoped>
.gb-av-wrap {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  user-select: none;
}
.gb-av-svg {
  width: 100%;
  height: 100%;
  display: block;
  overflow: visible;
}
.kb-comp-h0 {
  stop-color: var(--kb-brand-comp-h0, #f7f9f8);
}
.kb-comp-h1 {
  stop-color: var(--kb-brand-comp-h1, #c6d0cc);
}
.kb-comp-b0 {
  stop-color: var(--kb-brand-comp-b0, #f0f4f2);
}
.kb-comp-b1 {
  stop-color: var(--kb-brand-comp-b1, #bac5c1);
}
.gb-av-wrap.is-white .gb-av-shape {
  stroke: var(--kb-av-white-stroke, none);
  stroke-width: 1.5;
}
.gb-av-wrap.is-busy .gb-av-svg {
  animation: gb-bob 1.5s ease-in-out infinite;
}
@keyframes gb-bob {
  0%,
  100% {
    transform: translateY(0) scale(1);
  }
  50% {
    transform: translateY(-1.2px) scale(1.03);
  }
}

.gb-av--xs {
  width: 24px;
  height: 24px;
}
.gb-av--sm {
  width: 34px;
  height: 34px;
}
.gb-av--md {
  width: 40px;
  height: 40px;
}
.gb-av--lg {
  width: 54px;
  height: 54px;
}
.gb-av--xl {
  width: 64px;
  height: 64px;
}

.gb-star-badge {
  position: absolute;
  right: -1px;
  bottom: 0;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  background: var(--kb-star);
  border: 2.5px solid var(--kb-bg-active);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.gb-star-badge svg {
  width: 10px;
  height: 10px;
}

.gb-status-dot {
  position: absolute;
  right: -1px;
  bottom: -1px;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: var(--kb-blue-bright);
  border: 2px solid var(--kb-bg-sidebar);
}
.gb-status-dot.is-busy {
  background: var(--kb-blue-bright);
  animation: gb-pulse 1.2s ease-in-out infinite;
}
@keyframes gb-pulse {
  0%,
  100% {
    box-shadow: 0 0 0 0 rgba(79, 154, 255, 0.48);
  }
  50% {
    box-shadow: 0 0 0 4px rgba(79, 154, 255, 0);
  }
}
</style>
