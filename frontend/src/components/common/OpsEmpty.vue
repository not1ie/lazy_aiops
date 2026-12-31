<template>
  <div class="ops-empty-state">
    <div class="ops-empty-icon-box" aria-hidden="true">
      <component :is="iconComponent" :size="20" :stroke-width="1.65" />
    </div>
    <div class="ops-empty-title">{{ title }}</div>
    <p v-if="description" class="ops-empty-desc">{{ description }}</p>
    <div v-if="$slots.default" class="ops-empty-actions">
      <slot />
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { Activity, BellOff, Container, Inbox, Server, ShieldCheck } from 'lucide-vue-next'

const props = defineProps({
  icon: {
    type: String,
    default: 'inbox' // 'server' | 'container' | 'activity' | 'bell' | 'shield' | 'inbox'
  },
  title: {
    type: String,
    default: '暂无数据'
  },
  description: {
    type: String,
    default: ''
  }
})

const iconMap = {
  server: Server,
  container: Container,
  activity: Activity,
  bell: BellOff,
  shield: ShieldCheck,
  inbox: Inbox
}

const iconComponent = computed(() => iconMap[props.icon] || Inbox)
</script>

<style scoped>
.ops-empty-state {
  padding: 44px 24px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  gap: 8px;
}

.ops-empty-icon-box {
  width: 42px;
  height: 42px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background-color: var(--bg-muted);
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 4px;
}

.ops-empty-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
  line-height: 1.4;
}

.ops-empty-desc {
  margin: 0;
  max-width: 380px;
  font-size: 12.5px;
  color: var(--text-muted);
  line-height: 1.5;
}

.ops-empty-actions {
  margin-top: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
}
</style>
