<script setup lang="ts">
withDefaults(defineProps<{ size?: number }>(), { size: 20 })
</script>

<template>
  <svg :width="size" :height="size" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg">
    <circle cx="4.5" cy="15.5" r="2" fill="currentColor" />
    <path d="M3 9.5C8.24 9.5 12.5 13.76 12.5 19" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" />
    <path d="M3 3.5C11.56 3.5 18.5 10.44 18.5 19" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" />
  </svg>
</template>
