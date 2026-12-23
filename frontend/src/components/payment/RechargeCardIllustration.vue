<template>
  <svg viewBox="0 0 280 162" width="246" fill="none" aria-hidden="true" class="recharge-illustration">
    <defs>
      <linearGradient id="recharge-card-back" x2=".9" y2=".8">
        <stop stop-color="#3d6c9f" />
        <stop offset="1" stop-color="#203051" />
      </linearGradient>
      <linearGradient id="recharge-card-face" x2="1" y2=".7">
        <stop stop-color="#829bfa" />
        <stop offset=".58" stop-color="#536bc1" />
        <stop offset="1" stop-color="#334a8d" />
      </linearGradient>
      <linearGradient id="recharge-card-rim" x2=".5" y2="1">
        <stop stop-color="#deefff" />
        <stop offset="1" stop-color="#718de1" />
      </linearGradient>
      <linearGradient id="recharge-card-chip" x2=".9" y2=".8">
        <stop stop-color="#e5f0ff" />
        <stop offset="1" stop-color="#9bbaf2" />
      </linearGradient>
      <clipPath id="recharge-card-edge">
        <rect width="134" height="84" rx="12" />
      </clipPath>
    </defs>
    <g transform="rotate(-12 140 81)" stroke="#758edc">
      <ellipse cx="140" cy="81" rx="128" ry="44" stroke-opacity=".2" />
      <ellipse cx="140" cy="81" rx="106" ry="65" stroke-dasharray="2 6" stroke-opacity=".35" />
      <circle cx="32" cy="57" r="3" fill="#9aacec" />
      <circle cx="241" cy="108" r="2" fill="#67d4eb" />
    </g>
    <g transform="translate(92 10) rotate(12)">
      <rect width="128" height="80" rx="11" fill="url(#recharge-card-back)" stroke="#77cfe4" />
      <path d="M0 14h128v12H0z" fill="#141f3d" />
    </g>
    <g transform="translate(54 57) rotate(-10)">
      <rect y="4" width="134" height="84" rx="12" fill="#253773" />
      <rect width="134" height="84" rx="12" fill="url(#recharge-card-face)" stroke="url(#recharge-card-rim)" />
      <g clip-path="url(#recharge-card-edge)" stroke="#cad8ff" stroke-opacity=".3" stroke-width=".65">
        <path v-for="n in 12" :key="n" :d="`M${50 + 3 * n} 86C${52 + 3 * n} 44 ${100 + 4 * n} 56 ${88 + 3 * n} -5`" />
      </g>
      <rect x="15" y="18" width="23" height="17" rx="4" fill="url(#recharge-card-chip)" />
      <path stroke="#7d94d5" d="M23 18v17m7-17v17M15 26.5h8m7 0h8" />
      <path d="M16 54h61M16 65h32" stroke="#e6edff" stroke-width="4" stroke-linecap="round" />
    </g>
    <g stroke-linecap="round" stroke-linejoin="round">
      <circle cx="191" cy="112" r="27" fill="#14213c" stroke="#162341" stroke-width="5" />
      <circle cx="191" cy="112" r="26" fill="#1e345a" stroke="#80deea" stroke-width="1.6" />
      <path d="M191 98v15l9 5" stroke="#aeffff" stroke-width="3.5" />
      <path d="M52 23v12m-6-6h12" stroke="#aac0ff" stroke-width="2" />
      <path d="M238 71v10m-5-5h10" stroke="#7fe7ee" stroke-width="2" />
    </g>
  </svg>
</template>

<style scoped>
.recharge-illustration {
  max-width: 100%;
  height: auto;
  filter: drop-shadow(0 14px 23px #0a112b66);
}
</style>
