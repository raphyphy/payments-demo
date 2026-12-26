export function CardBrandLogo({ brand }: { brand: string }) {
  switch (brand.toLowerCase()) {
    case 'visa':
      return (
        <svg viewBox="0 0 64 22" width="52" height="18" aria-label="Visa" role="img">
          <text
            x="64"
            y="18"
            textAnchor="end"
            fill="#ffffff"
            fontFamily="Inter, Arial, sans-serif"
            fontStyle="italic"
            fontWeight="900"
            fontSize="21"
            letterSpacing="-1"
          >
            VISA
          </text>
        </svg>
      );
    case 'mastercard':
      return (
        <svg viewBox="0 0 46 28" width="44" height="26" aria-label="Mastercard" role="img">
          <circle cx="17" cy="14" r="12" fill="#eb001b" />
          <circle cx="29" cy="14" r="12" fill="#f79e1b" fillOpacity="0.92" />
          <path
            d="M23 4.6a12 12 0 0 0 0 18.8 12 12 0 0 0 0-18.8z"
            fill="#ff5f00"
          />
        </svg>
      );
    case 'amex':
      return (
        <svg viewBox="0 0 132 34" width="110" height="28" aria-label="American Express Platinum" role="img">
          <text
            x="132"
            y="11"
            textAnchor="end"
            fill="#ffffff"
            fontFamily="Inter, system-ui, sans-serif"
            fontWeight="800"
            fontSize="11"
            letterSpacing="0.6"
          >
            AMERICAN
          </text>
          <text
            x="132"
            y="22"
            textAnchor="end"
            fill="#ffffff"
            fontFamily="Inter, system-ui, sans-serif"
            fontWeight="800"
            fontSize="11"
            letterSpacing="0.6"
          >
            EXPRESS
          </text>
          <text
            x="132"
            y="32"
            textAnchor="end"
            fill="#112330"
            fontFamily="Inter, system-ui, sans-serif"
            fontWeight="700"
            fontSize="8.5"
            letterSpacing="1.2"
          >
            PLATINUM
          </text>
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 60 22" width="50" height="18" aria-label={brand} role="img">
          <text
            x="60"
            y="16"
            textAnchor="end"
            fill="#ffffff"
            fillOpacity="0.9"
            fontFamily="Inter, Arial, sans-serif"
            fontWeight="700"
            fontSize="12"
            letterSpacing="1.2"
          >
            {brand.toUpperCase()}
          </text>
        </svg>
      );
  }
}

export function EmvChipIcon() {
  return (
    <svg viewBox="0 0 44 32" width="38" height="28" aria-hidden="true">
      <defs>
        <linearGradient id="chipGold" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#fef08a" />
          <stop offset="45%" stopColor="#eab308" />
          <stop offset="100%" stopColor="#b45309" />
        </linearGradient>
      </defs>
      <rect x="1" y="1" width="42" height="30" rx="5" fill="url(#chipGold)" stroke="#92400e" strokeWidth="1" />
      <path
        d="M1 11h14M1 21h14M29 11h14M29 21h14M15 1v30M29 1v30M15 16h14"
        stroke="#78350f"
        strokeOpacity="0.55"
        strokeWidth="1.2"
        fill="none"
      />
    </svg>
  );
}

export function ContactlessIcon() {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none">
      <path d="M8.5 9.5a4 4 0 0 1 0 5" stroke="#ffffff" strokeOpacity="0.78" strokeWidth="1.8" strokeLinecap="round" />
      <path d="M11.8 6.8a8 8 0 0 1 0 10.4" stroke="#ffffff" strokeOpacity="0.78" strokeWidth="1.8" strokeLinecap="round" />
      <path d="M15.2 4.2a12 12 0 0 1 0 15.6" stroke="#ffffff" strokeOpacity="0.78" strokeWidth="1.8" strokeLinecap="round" />
    </svg>
  );
}
