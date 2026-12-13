<script lang="ts">
  const leads = [[153,178,55,230],[485,282,585,230],[461,403,550,452]] as const;
</script>
<svg viewBox="0 0 640 540" aria-hidden="true" focusable="false">
  <defs>
    <pattern id="mesh" width="80" height="44" patternUnits="userSpaceOnUse">
      <path d="M0 0L80 44M0 44L80 0" stroke="currentColor" opacity=".18" stroke-width=".8"/>
    </pattern>
    <pattern id="fins" width="5" height="5" patternUnits="userSpaceOnUse">
      <path d="M0 0V5" stroke="#000" stroke-width="3"/>
    </pattern>
    <radialGradient id="fade"><stop offset=".55" stop-color="white"/><stop offset="1" stop-color="white" stop-opacity="0"/></radialGradient>
    <mask id="field"><ellipse cx="320" cy="270" rx="350" ry="300" fill="url(#fade)"/></mask>
    <linearGradient id="alloy"><stop stop-color="#696968"/><stop offset=".47" stop-color="#252527"/><stop offset=".51" stop-color="#131315"/><stop offset="1" stop-color="#414144"/></linearGradient>
    <linearGradient id="glass"><stop stop-color="#fff" stop-opacity=".95"/><stop offset=".46" stop-color="#dddcd7" stop-opacity=".76"/><stop offset="1" stop-color="#fcfbfa" stop-opacity=".93"/></linearGradient>
    <linearGradient id="edge"><stop stop-color="#ff7027"/><stop offset=".48" stop-color="#e44808"/><stop offset=".51" stop-color="#ac2603"/><stop offset="1" stop-color="#f74000"/></linearGradient>
    <linearGradient id="fire" x2=".85" y2=".7"><stop stop-color="#ff984e"/><stop offset=".52" stop-color="#ff651d"/><stop offset="1" stop-color="#ff4300"/></linearGradient>
    <path id="plate" d="M-195 -8 -16 -107Q0 -116 16 -107L195 -8Q210 0 195 8L16 107Q0 116 -16 107L-195 8Q-210 0 -195 -8Z"/>
    <path id="wall" d="M-202 0V19Q-202 24 -195 28L-16 127Q0 136 16 127L195 28Q202 24 202 19V0Z"/>
    <g id="pins" fill="none" stroke="currentColor">
      {#each [-173,173] as x}
        <ellipse cx={x} rx="6" ry="3"/>
        <ellipse cy={x*.55} rx="6" ry="3"/>
      {/each}
    </g>
  </defs>
  <rect width="640" height="540" fill="url(#mesh)" mask="url(#field)"/>
  <g stroke="currentColor" opacity=".5" fill="none">
    <path d="M40 66 600 374M40 374 600 66M320 10V524M118 100V410M522 100V410" stroke-dasharray="3 5"/>
    {#each [80,560] as x}
      {#each [88,440] as y}
        <path transform={`translate(${x} ${y})`} d="M-6 0H6M0 -6V6"/>
      {/each}
    {/each}
  </g>
  <g transform="translate(320 352)">
    <use href="#plate" y="37" fill="#141315" opacity=".28" style="filter:blur(13px)"/>
    <use href="#wall" fill="url(#alloy)"/>
    <use href="#wall" fill="url(#fins)" opacity=".68"/>
    <use href="#plate" fill="url(#alloy)" stroke="#888"/>
    <use href="#plate" transform="scale(.88)" fill="none" stroke="#888"/>
    <use href="#pins" color="white"/>
    {#each [0,1,2] as n}
      <path d="M32 104l7 -4" transform={`translate(${n*12} ${-n*6.6})`} stroke="#ff7637" stroke-width="3"/>
    {/each}
  </g>
  {#each [263,230] as y}
    <g transform={`translate(320 ${y})`}>
      <use href="#wall" transform="scale(1 .99)" fill="url(#glass)" stroke="#8d8c89"/>
      <use href="#plate" fill="url(#glass)" stroke="#aaa9a4"/>
      <use href="#plate" fill="url(#mesh)" opacity=".65" color="#555"/>
      <use href="#pins" color="#888"/>
    </g>
  {/each}
  <g transform="translate(320 142)">
    <use href="#plate" y="66" fill="#ee4e00" opacity=".4" style="filter:blur(17px)"/>
    <use href="#wall" fill="url(#edge)"/>
    <use href="#plate" fill="url(#fire)" stroke="#ffac73"/>
    <use href="#pins" color="#ffccab"/>
    <g transform="matrix(1 .55 -1 .55 0 0)" fill="none" stroke="white" stroke-width="10">
      <path d="M-35 -37V38M-35 19Q-35 1 0 1T35 -33"/>
      <circle cx="-35" cy="-48" r="12"/><circle cx="-35" cy="49" r="12"/><circle cx="35" cy="-45" r="12"/>
    </g>
  </g>
  {#each leads as [x,y,a,b]}
    <path d={`M${x} ${y}L${a} ${b}h${a<320?-30:30}`} stroke="currentColor" opacity=".65" stroke-dasharray="3 3" fill="none"/>
    <circle cx={x} cy={y} r="4" fill="var(--brand)" stroke="white"/>
    <rect x={a+(a<320?-33:27)} y={b-3} width="6" height="6" fill="currentColor"/>
  {/each}
</svg>
<style>
  svg { display: block; width: 100%; color: var(--color-ink-2); }
</style>
