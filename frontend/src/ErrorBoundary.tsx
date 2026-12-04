import { Component, type ErrorInfo, type ReactNode } from 'react'

interface Props {
  children: ReactNode
}

interface State {
  error: Error | null
}

/**
 * مرز خطا: بدون آن، هر خطای رندر کل صفحه را سفید می‌کرد (BUG-039).
 * حالا پیام قابل خواندن و دکمه تلاش دوباره نشان داده می‌شود.
 */
export default class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    // برای عیب‌یابی در کنسول مرورگر
    console.error('UI crash:', error, info.componentStack)
  }

  render() {
    if (this.state.error) {
      return (
        <div className="stack">
          <div className="alert error">
            خطای غیرمنتظره در نمایش صفحه: {this.state.error.message}
          </div>
          <div className="row">
            <button className="primary" onClick={() => this.setState({ error: null })}>
              تلاش دوباره
            </button>
            <button className="ghost" onClick={() => window.location.reload()}>
              بارگذاری مجدد
            </button>
          </div>
        </div>
      )
    }
    return this.props.children
  }
}
