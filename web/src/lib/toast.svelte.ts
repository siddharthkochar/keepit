export interface Toast {
  message: string;
  label?: string;
  action?: () => void;
}

class Toasts {
  current = $state.raw<Toast | null>(null);
  #timer: ReturnType<typeof setTimeout> | undefined;

  show(message: string, label?: string, action?: () => void) {
    this.current = { message, label, action };
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => (this.current = null), action ? 8000 : 5000);
  }

  hide() {
    this.current = null;
  }
}

export const toasts = new Toasts();
