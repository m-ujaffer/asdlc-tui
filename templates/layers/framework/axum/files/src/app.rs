//! The routes of the service.

use axum::{Json, Router, extract::State, routing::get};
use serde_json::{Value, json};

use crate::settings::{Settings, Status};

/// Builds the routes.
pub fn router(settings: Settings) -> Router {
    Router::new()
        .route("/health/live", get(ok))
        .route("/health/ready", get(ok))
        .route("/health/agent", get(agent))
        .with_state(settings)
}

async fn ok() -> Json<Value> {
    Json(json!({"status": "ok"}))
}

async fn agent(State(settings): State<Settings>) -> Json<Status> {
    Json(settings.status())
}

#[cfg(test)]
mod tests {
    use axum::{body::Body, http::Request};
    use http_body_util::BodyExt;
    use tower::ServiceExt;

    use super::{Settings, router};

    async fn get(path: &str) -> (u16, String) {
        let settings = Settings {
            host: String::new(),
            port: 0,
            kill_switch: true,
        };
        let request = Request::get(path).body(Body::empty()).unwrap();
        let response = router(settings).oneshot(request).await.unwrap();
        let status = response.status().as_u16();
        let body = response.into_body().collect().await.unwrap().to_bytes();
        (status, String::from_utf8(body.to_vec()).unwrap())
    }

    #[tokio::test]
    async fn health_routes_answer() {
        for path in ["/health/live", "/health/ready"] {
            assert_eq!(get(path).await, (200, r#"{"status":"ok"}"#.into()));
        }
        assert!(get("/health/agent").await.1.contains(r#""stopped""#));
        assert_eq!(get("/private").await.0, 404);
    }
}
