import { Component, type ErrorInfo, type ReactNode } from "react";
import { StatusBadge } from "./StatusBadge";

export interface ErrorBoundaryProps {
  children: ReactNode;
  fallbackTitle?: string;
}

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends Component<
  ErrorBoundaryProps,
  ErrorBoundaryState
> {
  override state: ErrorBoundaryState = {
    hasError: false,
    message: "",
  };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      message: error.message || "Erreur de rendu inattendue.",
    };
  }

  override componentDidCatch(_error: Error, _info: ErrorInfo): void {
    // Error captured by derived state for accessible fallback rendering
  }

  private readonly handleReset = () => {
    this.setState({ hasError: false, message: "" });
  };

  override render(): ReactNode {
    if (this.state.hasError) {
      return (
        <section className="card card--rose" role="alert">
          <div className="row justify-between">
            <div className="row">
              <StatusBadge variant="failed" label="ERREUR RENDU" />
              <h2 className="card-title">
                {this.props.fallbackTitle ??
                  "Une erreur s'est produite dans cette vue"}
              </h2>
            </div>
            <button
              type="button"
              className="btn btn--primary btn--sm"
              onClick={this.handleReset}
            >
              Recharger la vue
            </button>
          </div>
          <p className="text-sm text-secondary mono-num m-0">
            {this.state.message}
          </p>
        </section>
      );
    }
    return this.props.children;
  }
}
