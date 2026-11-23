<template>
  <v-container class="assistant">
    <v-card>
      <v-card-title>{{ $t("assistant.title") }}</v-card-title>
      <v-card-subtitle>{{ $t("assistant.subtitle") }}</v-card-subtitle>
      <v-card-text>
        <div ref="log" class="assistant-log">
          <div
            v-for="(m, i) in messages"
            :key="i"
            :class="['assistant-msg', m.role, m.error ? 'error' : '']"
          >
            <!-- plain text only: the answer comes from an LLM and must never be rendered as HTML -->
            {{ m.text }}
          </div>
          <div v-if="loading" class="assistant-msg assistant">
            <v-progress-circular indeterminate size="18" width="2" />
            {{ $t("assistant.thinking") }}
          </div>
        </div>
      </v-card-text>
      <v-card-actions>
        <v-form class="assistant-form" @submit.prevent="send">
          <v-text-field
            v-model="question"
            :placeholder="$t('assistant.placeholder')"
            :disabled="loading"
            maxlength="2000"
            hide-details
            autofocus
          />
          <v-btn
            type="submit"
            color="primary"
            :disabled="loading || !question.trim()"
          >
            {{ $t("send") }}
          </v-btn>
        </v-form>
      </v-card-actions>
    </v-card>
  </v-container>
</template>

<script lang="ts">
import { Component, Vue } from "nuxt-property-decorator";

interface ChatMessage {
  role: "user" | "assistant";
  text: string;
  error?: boolean;
}

@Component({})
export default class AssistantPage extends Vue {
  $axios: any;
  $t: any;
  $refs: any;
  question: string = "";
  loading: boolean = false;
  messages: ChatMessage[] = [];

  head() {
    return {
      title: "AI assistant",
    };
  }

  async send() {
    const text = this.question.trim();
    if (!text || this.loading) return;
    this.messages.push({ role: "user", text });
    this.question = "";
    this.loading = true;
    this.scroll();
    try {
      // the axios instance adds the Bearer token of the logged user
      const res = await this.$axios.post("/ask", { text });
      this.messages.push({ role: "assistant", text: res.data.answer });
    } catch (e) {
      this.messages.push({
        role: "assistant",
        text: this.$t("assistant.error"),
        error: true,
      });
    } finally {
      this.loading = false;
      this.scroll();
    }
  }

  scroll() {
    this.$nextTick(() => {
      const el = this.$refs.log;
      if (el) el.scrollTop = el.scrollHeight;
    });
  }
}
</script>

<style scoped>
.assistant-log {
  height: 55vh;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.assistant-msg {
  max-width: 80%;
  padding: 8px 12px;
  border-radius: 12px;
  white-space: pre-wrap;
}
.assistant-msg.user {
  align-self: flex-end;
  background: #42b883;
  color: #fff;
}
.assistant-msg.assistant {
  align-self: flex-start;
  background: rgba(128, 128, 128, 0.15);
}
.assistant-msg.error {
  color: #fd5d93;
}
.assistant-form {
  display: flex;
  gap: 12px;
  width: 100%;
  align-items: center;
}
</style>
