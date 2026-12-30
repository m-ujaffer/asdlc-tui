import { Component, type ReactNode } from "react";

interface Props {
  readonly children: ReactNode;
  onError(error: unknown): void;
}

/** Keeps a broken page from taking the whole application down. */
export class ErrorBoundary extends Component<Props, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override componentDidCatch(error: unknown): void {
    this.props.onError(error);
  }

  override render(): ReactNode {
    return this.state.failed ? (
      <p role="alert">This page has a problem. Reload it, or open another page.</p>
    ) : (
      this.props.children
    );
  }
}
