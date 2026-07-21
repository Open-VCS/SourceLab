//! Pagination types for list endpoints.

use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

/// Query parameters for paginated list endpoints.
#[derive(Debug, Clone, Deserialize, Serialize, ToSchema)]
pub struct PaginationParams {
    /// Page number (1-indexed). Defaults to 1.
    #[serde(default = "default_page")]
    pub page: u64,

    /// Items per page. Defaults to 20, max 100.
    #[serde(default = "default_per_page")]
    pub per_page: u64,
}

fn default_page() -> u64 {
    1
}

fn default_per_page() -> u64 {
    20
}

impl PaginationParams {
    /// Clamp per_page to [1, 100] and compute the offset for SQL LIMIT/OFFSET.
    #[must_use]
    pub fn limit_and_offset(&self) -> (u64, u64) {
        let per_page = self.per_page.clamp(1, 100);
        let page = self.page.max(1);
        let offset = (page - 1) * per_page;
        (per_page, offset)
    }
}

/// A single page of results.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct PaginatedResponse<T> {
    /// The items on this page.
    pub items: Vec<T>,

    /// Total number of items across all pages.
    pub total: u64,

    /// Current page number (1-indexed).
    pub page: u64,

    /// Items per page.
    pub per_page: u64,

    /// Total number of pages.
    pub total_pages: u64,
}

impl<T> PaginatedResponse<T> {
    /// Create a new paginated response.
    pub fn new(items: Vec<T>, total: u64, page: u64, per_page: u64) -> Self {
        let total_pages = if per_page == 0 {
            0
        } else {
            (total + per_page - 1) / per_page
        };
        Self {
            items,
            total,
            page,
            per_page,
            total_pages,
        }
    }
}

/// Query parameters for filtering issues by state.
#[derive(Debug, Clone, Deserialize, Serialize, ToSchema)]
pub struct IssueFilterParams {
    /// Filter by issue state: "open" or "closed".
    pub state: Option<String>,

    /// Pagination parameters.
    #[serde(flatten)]
    pub pagination: PaginationParams,
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn limit_and_offset_default_page() {
        let params = PaginationParams {
            page: 1,
            per_page: 20,
        };
        assert_eq!(params.limit_and_offset(), (20, 0));
    }

    #[test]
    fn limit_and_offset_page_3() {
        let params = PaginationParams {
            page: 3,
            per_page: 10,
        };
        assert_eq!(params.limit_and_offset(), (10, 20));
    }

    #[test]
    fn limit_and_offset_clamps_per_page_max() {
        let params = PaginationParams {
            page: 1,
            per_page: 200,
        };
        assert_eq!(params.limit_and_offset(), (100, 0));
    }

    #[test]
    fn limit_and_offset_clamps_per_page_min() {
        let params = PaginationParams {
            page: 1,
            per_page: 0,
        };
        assert_eq!(params.limit_and_offset(), (1, 0));
    }

    #[test]
    fn limit_and_offset_clamps_page_min() {
        let params = PaginationParams {
            page: 0,
            per_page: 10,
        };
        assert_eq!(params.limit_and_offset(), (10, 0));
    }

    #[test]
    fn paginated_response_total_pages() {
        let resp: PaginatedResponse<String> =
            PaginatedResponse::new(vec![], 50, 1, 20);
        assert_eq!(resp.total_pages, 3);
    }

    #[test]
    fn paginated_response_exact_division() {
        let resp: PaginatedResponse<String> =
            PaginatedResponse::new(vec![], 40, 1, 20);
        assert_eq!(resp.total_pages, 2);
    }

    #[test]
    fn paginated_response_zero_per_page() {
        let resp: PaginatedResponse<String> =
            PaginatedResponse::new(vec![], 10, 1, 0);
        assert_eq!(resp.total_pages, 0);
    }

    #[test]
    fn paginated_response_empty() {
        let resp: PaginatedResponse<String> =
            PaginatedResponse::new(vec![], 0, 1, 20);
        assert_eq!(resp.total_pages, 0);
        assert!(resp.items.is_empty());
    }
}
