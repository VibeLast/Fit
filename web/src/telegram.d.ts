export {}

declare global {
  interface Window {
    Telegram?: {
      WebApp?: {
        initData: string
        ready(): void
        expand(): void
        HapticFeedback?: {
          impactOccurred(style: 'light' | 'medium'): void
          notificationOccurred(type: 'success'): void
        }
        BackButton?: {
          show(): void
          hide(): void
          onClick(callback: () => void): void
          offClick(callback: () => void): void
        }
      }
    }
  }
}
