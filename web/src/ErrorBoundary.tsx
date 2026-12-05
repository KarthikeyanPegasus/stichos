import { Component, ErrorInfo, ReactNode } from "react";

type Props = { children: ReactNode };
type State = { error: Error | null };

export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Unhandled UI error", error, info.componentStack);
  }

  render() {
    if (!this.state.error) return this.props.children;
    return (
      <div className="splash">
        <div className="page-error" role="alert">
          <div>
            <strong>This screen could not be displayed</strong>
            <p className="muted small">{this.state.error.message}</p>
          </div>
          <div className="row-actions">
            <button className="btn btn-primary btn-sm" onClick={() => this.setState({ error: null })}>Try again</button>
            <button className="btn btn-ghost btn-sm" onClick={() => window.location.reload()}>Reload</button>
          </div>
        </div>
      </div>
    );
  }
}
