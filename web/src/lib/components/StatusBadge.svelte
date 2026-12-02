<script>
  import { Circle, CircleCheck, CircleDot, Clock, TriangleAlert } from '@lucide/svelte';

  const VARIANT_META = {
    confirmed: {
      defaultLabel: 'Confirmed',
      classes: 'text-confirmed bg-confirmed-bg border-confirmed/30'
    },
    worked: {
      defaultLabel: 'Worked',
      classes: 'text-worked bg-worked-bg border-worked/30'
    },
    queued: {
      defaultLabel: 'Queued',
      classes: 'text-queued bg-queued-bg border-queued/30'
    },
    unworked: {
      defaultLabel: 'Unworked',
      classes: 'text-unworked bg-unworked-bg border-border'
    },
    alert: {
      defaultLabel: 'Alert',
      classes: 'text-alert bg-alert-bg border-alert/35'
    }
  };

  let {
    variant = 'unworked',
    label = '',
    title = ''
  } = $props();

  let safeVariant = $derived(VARIANT_META[variant] ? variant : 'unworked');
  let meta = $derived(VARIANT_META[safeVariant]);
  let text = $derived(label || meta.defaultLabel);
</script>

<span
  class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border text-xs font-semibold leading-snug whitespace-nowrap {meta.classes}"
  title={title || text}
>
  {#if safeVariant === 'confirmed'}
    <CircleCheck class="w-3 h-3 shrink-0" aria-hidden="true" />
  {:else if safeVariant === 'worked'}
    <CircleDot class="w-3 h-3 shrink-0" aria-hidden="true" />
  {:else if safeVariant === 'queued'}
    <Clock class="w-3 h-3 shrink-0" aria-hidden="true" />
  {:else if safeVariant === 'alert'}
    <TriangleAlert class="w-3 h-3 shrink-0" aria-hidden="true" />
  {:else}
    <Circle class="w-3 h-3 shrink-0" aria-hidden="true" />
  {/if}
  <span>{text}</span>
</span>
