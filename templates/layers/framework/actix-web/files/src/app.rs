//! The routes of the service.

use actix_web::{
    Responder,
    web::{Data, Json, ServiceConfig, get},
};
use serde_json::json;

use crate::settings::Settings;

/// Adds the routes. The application needs `Settings` as its data.
pub fn routes(config: &mut ServiceConfig) {
    config
        .route("/health/live", get().to(ok))
        .route("/health/ready", get().to(ok))
        .route("/health/agent", get().to(agent));
}

async fn ok() -> impl Responder {
    Json(json!({"status": "ok"}))
}

async fn agent(settings: Data<Settings>) -> impl Responder {
    Json(settings.status())
}

#[cfg(test)]
mod tests {
    use actix_web::{App, test, web::Data};

    use super::{Settings, routes};

    async fn get(path: &str) -> (u16, String) {
        let settings = Settings {
            host: String::new(),
            port: 0,
            kill_switch: true,
        };
        let app = App::new().app_data(Data::new(settings)).configure(routes);
        let service = test::init_service(app).await;
        let request = test::TestRequest::get().uri(path).to_request();
        let response = test::call_service(&service, request).await;
        let status = response.status().as_u16();
        let body = test::read_body(response).await;
        (status, String::from_utf8(body.to_vec()).unwrap())
    }

    #[actix_web::test]
    async fn health_routes_answer() {
        for path in ["/health/live", "/health/ready"] {
            assert_eq!(get(path).await, (200, r#"{"status":"ok"}"#.into()));
        }
        assert!(get("/health/agent").await.1.contains(r#""stopped""#));
        assert_eq!(get("/private").await.0, 404);
    }
}
