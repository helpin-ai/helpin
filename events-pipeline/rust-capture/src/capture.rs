use std::sync::Arc;

use bytes::Bytes;

use crate::auth::http_tokens::HttpTokens;
use axum::extract::{Query, State};
use axum::http::HeaderMap;
use axum::Json;
use axum_macros::debug_handler;
use base64::Engine;
use chrono::Utc;
use uuid::Uuid;

use crate::api::{CaptureError, CaptureResponse, CaptureResponseCode};
use crate::auth::authorization::{self, AuthorizedCredential, CredentialKind};
use crate::commercial_event_catalog_generated::{
    has_server_only_company_field, is_server_only_event,
};
use crate::events::event::{
    Event, EventFormData, EventIdentityProvenance, EventQuery, ProcessedEvent,
};
use crate::router;
use crate::sinks;

#[debug_handler]
pub async fn event(
    state: State<router::State>,
    Query(EventQuery { query_params }): Query<EventQuery>,
    headers: HeaderMap,
    body: Bytes,
) -> Result<Json<CaptureResponse>, CaptureError> {
    tracing::debug!(len = body.len(), "new event request");

    let authorized = authorization::validate_token(
        query_params.clone(),
        headers.clone(),
        state.http_tokens.clone(),
    )
    .map_err(|reason| {
        metrics::increment_counter!("capture_authorization_failures_total", "reason" => reason.to_string());
        CaptureError::TokenValidationError
    })?;

    if authorized.credential_kind == CredentialKind::Browser {
        let origin = headers
            .get("origin")
            .and_then(|value| value.to_str().ok())
            .unwrap_or_default();
        if origin.is_empty()
            || !authorized
                .allowed_origins
                .iter()
                .any(|allowed| allowed == origin)
        {
            metrics::increment_counter!(
                "capture_origin_mismatches_total",
                "installation_id" => authorized.installation_id.clone()
            );
        }
    }

    // Use only the installation ID in event data, including error paths.
    let token = Some(authorized.installation_id.clone());

    let events = match headers
        .get("content-type")
        .map_or("", |v| v.to_str().unwrap_or(""))
    {
        "application/x-www-form-urlencoded" => {
            let input: EventFormData = serde_urlencoded::from_bytes(&body).map_err(|e| {
                CaptureError::RequestDecodingError(format!("Invalid form data: {}", e))
            })?;
            let payload = base64::engine::general_purpose::STANDARD
                .decode(input.data)
                .map_err(|e| {
                    CaptureError::RequestDecodingError(format!("Invalid base64 data: {}", e))
                })?;
            Event::from_bytes(payload.into(), headers, query_params, token)
        }
        _ => Event::from_bytes(body, headers, query_params, token),
    };

    let events = events
        .map_err(|_| CaptureError::RequestDecodingError("JSON payload is invalid".to_string()))?;

    if events.is_empty() {
        return Err(CaptureError::EmptyBatch);
    }

    process_events(state.sink.clone(), events, &authorized).await?;

    Ok(Json(CaptureResponse {
        status: CaptureResponseCode::Ok,
    }))
}

fn process_single_event(
    mut event: Event,
    authorization: &AuthorizedCredential,
    verified: bool,
) -> Result<ProcessedEvent, CaptureError> {
    if authorization.credential_kind == CredentialKind::Browser
        && (is_server_only_event(&event.event_type)
            || event
                .company
                .as_ref()
                .is_some_and(has_server_only_company_field))
    {
        return Err(CaptureError::ForbiddenCommercialEvent);
    }
    let identity_provenance = event_identity_provenance(&event, authorization, verified);
    event.user.remove("identity_verification");
    event.api_key = authorization.installation_id.clone();
    Ok(ProcessedEvent {
        event,
        event_id: Uuid::new_v4(),
        authorization: Some(authorization.clone()),
        identity_provenance,
    })
}

fn event_identity_provenance(
    event: &Event,
    authorization: &AuthorizedCredential,
    verified: bool,
) -> EventIdentityProvenance {
    if authorization.credential_kind == CredentialKind::Server {
        return EventIdentityProvenance {
            identity_method: "server_event".to_string(),
            identity_trust: "verified".to_string(),
            verified_at: Some(Utc::now().to_rfc3339()),
            verifier_version: Some("transport:v1".to_string()),
        };
    }

    let email = event
        .user
        .get("email")
        .and_then(|value| value.as_str())
        .unwrap_or_default()
        .trim()
        .to_lowercase();
    let external_user_id = event
        .user
        .get("id")
        .and_then(event_identity_value)
        .unwrap_or_default();
    let company_external_id = event
        .company
        .as_ref()
        .and_then(|company| company.get("id"))
        .and_then(event_identity_value)
        .unwrap_or_default();
    if email.is_empty() && external_user_id.is_empty() && company_external_id.is_empty() {
        return EventIdentityProvenance::default();
    }

    if verified {
        EventIdentityProvenance {
            identity_method: "signed_widget".to_string(),
            identity_trust: "verified".to_string(),
            verified_at: Some(Utc::now().to_rfc3339()),
            verifier_version: Some("v1".to_string()),
        }
    } else {
        EventIdentityProvenance {
            identity_method: "browser_claim".to_string(),
            identity_trust: "untrusted".to_string(),
            verified_at: None,
            verifier_version: None,
        }
    }
}

fn event_identity_value(value: &serde_json::Value) -> Option<String> {
    value
        .as_str()
        .map(ToString::to_string)
        .or_else(|| value.as_i64().map(|number| number.to_string()))
}

// Only route unprivileged traffic from the cache. Signed browser claims and
// server events need a fresh decision for each batch, including during outages.
async fn verify_batch(
    events: &[Event],
    auth: &AuthorizedCredential,
) -> Result<Vec<bool>, CaptureError> {
    let mut decisions = vec![false; events.len()];
    let mut indexes = Vec::new();
    let mut identities = Vec::new();
    if auth.credential_kind == CredentialKind::Browser {
        for (i, event) in events.iter().enumerate() {
            let Some(proof) = event
                .user
                .get("identity_verification")
                .and_then(|v| v.as_object())
            else {
                continue;
            };
            let Some(issued) = proof.get("issued_at").and_then(|v| v.as_i64()) else {
                continue;
            };
            let Some(expires) = proof.get("expires_at").and_then(|v| v.as_i64()) else {
                continue;
            };
            let Some(signature) = proof.get("signature").and_then(|v| v.as_str()) else {
                continue;
            };
            if proof.get("version").and_then(|v| v.as_str()) != Some("v1") || signature.len() != 64
            {
                continue;
            }
            indexes.push(i);
            identities.push(serde_json::json!({
                "email":event.user.get("email").and_then(|v|v.as_str()).unwrap_or_default(),
                "external_user_id":event.user.get("id").and_then(event_identity_value).unwrap_or_default(),
                "company":{"id":event.company.as_ref().and_then(|c|c.get("id")).and_then(event_identity_value).unwrap_or_default()},
                "identity_verification":{"issued_at":issued,"expires_at":expires,"signature":signature,"version":"v1"}
            }));
        }
        if indexes.is_empty() {
            return Ok(decisions);
        }
    } else if auth.event_hash.is_empty() {
        return Err(CaptureError::TokenValidationError);
    }
    let verified = HttpTokens::verify(serde_json::json!({
        "installation_id":auth.installation_id,"workspace_id":auth.workspace_id,
        "widget_key":auth.browser_key,"event_hash":auth.event_hash,"identities":identities
    }))
    .await?;
    if verified.len() != indexes.len() {
        return Err(CaptureError::TokenValidationError);
    }
    for (index, valid) in indexes.into_iter().zip(verified) {
        decisions[index] = valid
    }
    Ok(decisions)
}

pub async fn process_events(
    sink: Arc<dyn sinks::EventSink + Send + Sync>,
    events: Vec<Event>,
    authorization: &AuthorizedCredential,
) -> Result<(), CaptureError> {
    tracing::debug!(count = events.len(), "processing events");

    let verified = verify_batch(&events, authorization).await?;
    let mut events: Vec<ProcessedEvent> = events
        .into_iter()
        .zip(verified)
        .map(|(event, valid)| process_single_event(event, authorization, valid))
        .collect::<Result<Vec<_>, _>>()?;

    if events.len() == 1 {
        let event = sinks::EventTypes::Processed(events.pop().expect("single event"));
        sink.send(event).await?;
    } else {
        let event_batch = events
            .into_iter()
            .map(sinks::EventTypes::Processed)
            .collect::<Vec<_>>();
        sink.send_batch(event_batch).await?;
    }

    Ok(())
}

#[cfg(test)]
mod tests {
    use crate::auth::authorization::{AuthorizedCredential, CredentialKind};
    use crate::auth::http_tokens::{HttpTokens, Token};
    use crate::health::HealthRegistry;
    use crate::sinks;
    use crate::sinks::print_sink::PrintSink;
    use crate::utils::time::SystemTime;
    use std::collections::HashMap;
    use std::sync::Arc;

    use serde_json::json;

    use super::{process_events, process_single_event};
    use crate::events::event::Event;
    use crate::router::State;

    fn test_authorization() -> AuthorizedCredential {
        AuthorizedCredential {
            workspace_id: "00000000-0000-0000-0000-000000000001".to_string(),
            credential_kind: CredentialKind::Browser,
            installation_id: "installation-1".to_string(),
            allowed_origins: vec!["http://localhost".to_string()],
            identity_verification_mode: "report_only".to_string(),
            event_hash: String::new(),
            browser_key: "secret_api_key".to_string(),
        }
    }

    #[tokio::test]
    async fn all_events_have_same_token() {
        let http_tokens = Arc::new(HttpTokens::from_tokens(vec![Token {
            id: String::from("1"),
            workspace_id: String::from("00000000-0000-0000-0000-000000000001"),
            client_secret: String::from("secret_api_key"),
            event_hashes: vec![crate::auth::authorization::fingerprint("secret_token")],
            origins: vec![String::from("localhost")],
            identity_verification_mode: String::from("report_only"),
        }]));
        let state = State {
            http_tokens: http_tokens.clone(),
            sink: Arc::new(PrintSink {}),
            timesource: Arc::new(SystemTime {}),
            health: HealthRegistry::new(),
        };

        let events = vec![
            Event {
                api_key: String::from("hello"),
                event_type: String::new(),
                user: HashMap::new(),
                ..Default::default()
            },
            Event {
                api_key: String::from("hello"),
                event_type: String::new(),
                user: HashMap::from([(String::from("token"), json!("hello"))]),
                ..Default::default()
            },
        ];

        let processed = process_events(state.sink, events, &test_authorization()).await;
        assert!(processed.is_ok());
    }

    #[tokio::test]
    async fn test_process_single_event() {
        let sink: Arc<dyn sinks::EventSink + Send + Sync> = Arc::new(PrintSink {});
        let events = vec![Event {
            api_key: String::from("test_key"),
            event_type: String::from("page_view"),
            user: HashMap::new(),
            ..Default::default()
        }];

        // Single event goes through send() path
        let result = process_events(sink, events, &test_authorization()).await;
        assert!(result.is_ok());
    }

    #[test]
    fn processed_events_do_not_retain_credentials_or_identity_proofs() {
        let authorization = test_authorization();
        let event = Event {
            api_key: authorization.browser_key.clone(),
            event_type: String::from("identify"),
            user: HashMap::from([
                (String::from("email"), json!("person@example.com")),
                (
                    String::from("identity_verification"),
                    json!({"version": "v1", "signature": "secret-proof"}),
                ),
            ]),
            ..Default::default()
        };

        let processed = process_single_event(event, &authorization, false).unwrap();

        assert_eq!(processed.event.api_key, authorization.installation_id);
        assert!(!processed.event.user.contains_key("identity_verification"));
    }

    #[test]
    fn browser_credentials_cannot_submit_reserved_commercial_events() {
        let event = Event {
            api_key: String::from("test_key"),
            event_type: String::from("payment_failed"),
            user: HashMap::new(),
            ..Default::default()
        };

        let result = process_single_event(event, &test_authorization(), false);
        assert!(matches!(
            result,
            Err(crate::api::CaptureError::ForbiddenCommercialEvent)
        ));
    }

    #[test]
    fn browser_credentials_cannot_submit_commercial_state() {
        let event = Event {
            api_key: String::from("test_key"),
            event_type: String::from("group"),
            user: HashMap::new(),
            company: Some(HashMap::from([(
                String::from("commercial_state"),
                json!({"subscription_status": "active"}),
            )])),
            ..Default::default()
        };

        let result = process_single_event(event, &test_authorization(), false);
        assert!(matches!(
            result,
            Err(crate::api::CaptureError::ForbiddenCommercialEvent)
        ));
    }

    #[test]
    fn browser_credentials_cannot_hide_commercial_state_in_custom_fields() {
        let event = Event {
            api_key: String::from("test_key"),
            event_type: String::from("group"),
            user: HashMap::new(),
            company: Some(HashMap::from([(
                String::from("custom"),
                json!({"commercial_state": {"subscription_status": "active"}}),
            )])),
            ..Default::default()
        };

        let result = process_single_event(event, &test_authorization(), false);
        assert!(matches!(
            result,
            Err(crate::api::CaptureError::ForbiddenCommercialEvent)
        ));
    }

    #[tokio::test]
    async fn test_process_events_empty_batch() {
        let sink: Arc<dyn sinks::EventSink + Send + Sync> = Arc::new(PrintSink {});
        let events: Vec<Event> = vec![];

        // process_events called with empty vec — no events to process, returns Ok
        // (the empty check happens in the capture handler, not process_events)
        let result = process_events(sink, events, &test_authorization()).await;
        // Empty iter collects to empty vec, then events.len() == 0, neither branch executes
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_process_events_batch_path() {
        let sink: Arc<dyn sinks::EventSink + Send + Sync> = Arc::new(PrintSink {});
        let events = vec![
            Event {
                api_key: String::from("key1"),
                event_type: String::from("ev1"),
                user: HashMap::new(),
                ..Default::default()
            },
            Event {
                api_key: String::from("key2"),
                event_type: String::from("ev2"),
                user: HashMap::new(),
                ..Default::default()
            },
            Event {
                api_key: String::from("key3"),
                event_type: String::from("ev3"),
                user: HashMap::new(),
                ..Default::default()
            },
        ];

        // Multiple events go through send_batch() path
        let result = process_events(sink, events, &test_authorization()).await;
        assert!(result.is_ok());
    }

    /// Test that a failing sink propagates CaptureError correctly.
    mod failing_sink_tests {
        use super::*;
        use crate::api::CaptureError;
        use crate::sinks::{EventSink, EventTypes};
        use async_trait::async_trait;

        struct FailingSink;

        #[async_trait]
        impl EventSink for FailingSink {
            async fn send(&self, _event: EventTypes) -> Result<(), CaptureError> {
                Err(CaptureError::RetryableSinkError)
            }
            async fn send_batch(&self, _events: Vec<EventTypes>) -> Result<(), CaptureError> {
                Err(CaptureError::RetryableSinkError)
            }
        }

        #[tokio::test]
        async fn test_single_event_sink_error_propagates() {
            let sink: Arc<dyn sinks::EventSink + Send + Sync> = Arc::new(FailingSink);
            let events = vec![Event {
                api_key: String::from("key"),
                event_type: String::from("ev"),
                user: HashMap::new(),
                ..Default::default()
            }];

            let result = process_events(sink, events, &test_authorization()).await;
            assert!(result.is_err(), "Sink error should propagate");
        }

        #[tokio::test]
        async fn test_batch_sink_error_propagates() {
            let sink: Arc<dyn sinks::EventSink + Send + Sync> = Arc::new(FailingSink);
            let events = vec![
                Event {
                    api_key: String::from("k1"),
                    event_type: String::from("e1"),
                    user: HashMap::new(),
                    ..Default::default()
                },
                Event {
                    api_key: String::from("k2"),
                    event_type: String::from("e2"),
                    user: HashMap::new(),
                    ..Default::default()
                },
            ];

            let result = process_events(sink, events, &test_authorization()).await;
            assert!(result.is_err(), "Batch sink error should propagate");
        }
    }
}
