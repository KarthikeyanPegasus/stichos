import type { ReactNode } from "react";
import { sewioLogo } from "./assets";
import { siteURL } from "./host";

export type LegalKind = "privacy" | "terms";

const LAST_UPDATED = "6 December 2026";
const CONTACT_EMAIL = "privacy@sewio.app";
const SUPPORT_EMAIL = "support@sewio.app";

type Section = {
  id: string;
  title: string;
  body: ReactNode;
};

const privacySections: Section[] = [
  {
    id: "who-we-are",
    title: "1. Who we are and what this policy covers",
    body: (
      <>
        <p>
          Sewio is a cloud workspace for garment, textile and job-work units. It brings orders,
          sampling, planning, production, inventory, quality, workforce, billing and a buyer
          storefront onto one timeline. In this policy, “Sewio”, “we”, “us” and “our” refer to the
          operator that provides the Sewio service to your organisation.
        </p>
        <p>
          This policy explains how we collect, use, share and protect personal information when you
          visit our website, create or use a Sewio workspace, sign in to a buyer or worker portal,
          or contact us. It applies to the public website, the administration applications, the
          buyer storefront and portal, the worker portal and related support channels.
        </p>
        <p>
          Where your organisation uses Sewio to manage its own customers, workers or suppliers, your
          organisation is normally the controller of that information and we act as its processor.
          In that case, your organisation’s own privacy notice applies to how it uses your information,
          and you should contact it first with any request. We also act as a controller for the
          information we collect to operate our website, create and secure accounts, provide support
          and manage our commercial relationship with your organisation.
        </p>
      </>
    ),
  },
  {
    id: "information-we-collect",
    title: "2. Information we collect",
    body: (
      <>
        <p>We collect the following categories of information:</p>
        <ul>
          <li>
            <strong>Account and identity information.</strong> Name, email address, phone number,
            password hash, profile details, company membership, role and permissions, multi-factor
            authentication secrets, and session metadata such as device type, browser and a hashed
            IP address.
          </li>
          <li>
            <strong>Business and workspace information.</strong> Business or legal name, display name,
            business type, logo, address, tax identifiers such as GSTIN, financial year, currency,
            timezone, language, locations, shifts, catalogue, prices, orders, invoices and the other
            records your team chooses to enter.
          </li>
          <li>
            <strong>Buyer and customer information.</strong> Customer contacts, billing and shipping
            addresses, phone numbers, email addresses, tax identifiers, order and invoice history,
            portal account details and communications relating to an order or support request.
          </li>
          <li>
            <strong>Worker information.</strong> Worker name, worker code, phone number, attendance,
            leave, shift, skill, wage type and rate, and payroll amounts, where your organisation uses
            the workforce module.
          </li>
          <li>
            <strong>Payment and billing information.</strong> Plan, subscription status, invoices,
            receipts and payment references. Payments are processed by a payment provider such as
            Razorpay, Stripe or PayPal. We do not store full card numbers, card security codes or bank
            credentials on our systems.
          </li>
          <li>
            <strong>Integration information.</strong> Configuration and credentials for services your
            organisation connects, such as payment gateways, calendars, webhooks, WhatsApp or SMS
            providers. Credentials are encrypted at rest where the deployment supports encryption.
          </li>
          <li>
            <strong>Usage and technical information.</strong> Request method, path, status, duration,
            correlation identifiers, log and audit events, feature usage, error diagnostics and
            approximate location derived from network information. Our application logs are designed
            not to record request bodies or query strings containing personal information.
          </li>
          <li>
            <strong>Uploaded content.</strong> Documents, logos, invoices, quality evidence and other
            files your organisation uploads. Uploads are access-controlled, and only images that a
            published storefront references may be served publicly.
          </li>
          <li>
            <strong>Communications.</strong> Messages you send to support, feedback, survey responses,
            and records of calls or chats where we provide them.
          </li>
        </ul>
        <p>
          We do not intentionally collect special-category information, national identity numbers,
          card data, biometric templates or information about children through the service. Please do
          not upload such information unless your organisation has a lawful basis and has agreed it
          with us in writing.
        </p>
      </>
    ),
  },
  {
    id: "how-we-collect",
    title: "3. How we collect information",
    body: (
      <>
        <ul>
          <li>Directly from you when you register, sign in, complete onboarding, submit a form or contact support.</li>
          <li>From your organisation when it creates your account, assigns your role or enters records about you.</li>
          <li>From buyers, workers and other people who use a storefront, portal or public form that your organisation publishes.</li>
          <li>From connected services that your organisation chooses to enable, such as a payment, calendar or messaging provider.</li>
          <li>Automatically from your browser or device when you use the website or applications, including cookies and similar technologies described below.</li>
        </ul>
      </>
    ),
  },
  {
    id: "how-we-use",
    title: "4. How we use information",
    body: (
      <>
        <p>We use personal information to:</p>
        <ul>
          <li>Create, authenticate, secure and administer accounts, memberships, sessions and permissions.</li>
          <li>Provide the service, including orders, production, inventory, billing, payroll, reporting, storefront and portal features.</li>
          <li>Process subscriptions, invoices and payments, and manage renewals, trials and plan limits.</li>
          <li>Send transactional messages such as invitations, password resets, verification messages, order updates and service notices.</li>
          <li>Provide customer support, investigate incidents and respond to requests.</li>
          <li>Monitor performance, diagnose errors, prevent abuse, enforce rate limits and protect the security of the service.</li>
          <li>Comply with legal, tax, accounting and regulatory obligations, and establish or defend legal claims.</li>
          <li>Improve the product using aggregated or de-identified information, and understand which features are used.</li>
          <li>Send product and commercial communications where permitted, with an opt-out for marketing messages.</li>
        </ul>
        <p>
          We do not sell personal information, and we do not use tenant business data for advertising.
        </p>
      </>
    ),
  },
  {
    id: "legal-bases",
    title: "5. Legal bases for processing",
    body: (
      <>
        <p>
          Where data protection law requires a legal basis, we rely on one or more of the following:
        </p>
        <ul>
          <li><strong>Contract.</strong> Processing needed to provide the service and perform our agreement with your organisation.</li>
          <li><strong>Legitimate interests.</strong> Securing the service, preventing fraud and abuse, improving the product, and communicating with business contacts, balanced against your rights.</li>
          <li><strong>Legal obligation.</strong> Keeping tax, accounting, invoice and audit records, and responding to lawful requests.</li>
          <li><strong>Consent.</strong> Where we ask for consent, for example for certain marketing communications or optional cookies.</li>
        </ul>
        <p>
          Where we process information on behalf of your organisation, your organisation is responsible
          for identifying its legal basis and for providing the relevant notices to its staff, buyers
          and workers.
        </p>
      </>
    ),
  },
  {
    id: "sharing",
    title: "6. How we share information",
    body: (
      <>
        <p>We share personal information only as described in this policy, including:</p>
        <ul>
          <li>
            <strong>With your organisation.</strong> Owners, administrators and authorised members can
            access workspace records according to their roles and permissions.
          </li>
          <li>
            <strong>With service providers.</strong> Hosting, database, storage, email, SMS or
            messaging, payment, monitoring and support providers that help us run Sewio. They are
            bound to use the information only for the services they provide.
          </li>
          <li>
            <strong>With connected third parties you choose.</strong> When your organisation enables a
            payment, calendar, messaging or similar integration, information is exchanged with that
            provider under its own terms and privacy policy.
          </li>
          <li>
            <strong>For legal and safety reasons.</strong> Where required by law, court order or a
            competent authority, or where necessary to protect rights, safety and the integrity of the
            service.
          </li>
          <li>
            <strong>In a corporate transaction.</strong> In connection with a merger, acquisition,
            financing or sale of assets, subject to appropriate confidentiality protections.
          </li>
        </ul>
        <p>
          A current list of subprocessor categories is available in the compliance section of the
          workspace and from our privacy contact. We require providers that handle tenant data to
          accept data-protection obligations consistent with this policy.
        </p>
      </>
    ),
  },
  {
    id: "payments",
    title: "7. Payments",
    body: (
      <>
        <p>
          Subscription and buyer payments may be processed by third-party payment providers. When you
          pay, you provide payment details directly to the provider, and we receive limited information
          such as the payment status, amount, currency, provider reference and the last few digits or
          brand of a payment method where the provider supplies it. Our payment providers handle card
          and bank information under their own security standards and privacy policies.
        </p>
      </>
    ),
  },
  {
    id: "cookies",
    title: "8. Cookies and similar technologies",
    body: (
      <>
        <p>
          We use strictly necessary cookies and similar storage to keep you signed in, protect against
          cross-site request forgery, remember preferences such as theme and language, and balance
          sessions. These technologies are required for the service to work.
        </p>
        <p>
          Where enabled, we may use limited analytics or error-monitoring technologies to understand
          performance and diagnose problems. We do not use cookies to sell personal information. You
          can block or delete cookies through your browser, but blocking essential cookies may prevent
          sign-in and other features from working.
        </p>
      </>
    ),
  },
  {
    id: "retention",
    title: "9. How long we keep information",
    body: (
      <>
        <p>
          We keep personal information for as long as needed to provide the service, meet our
          contractual and legal obligations, resolve disputes and enforce agreements. Retention
          periods depend on the type of record and the law that applies. As a guide:
        </p>
        <ul>
          <li>Staff sessions are typically kept for days and buyer portal sessions for up to about a month.</li>
          <li>Notifications are typically kept for about 90 days, and audit logs for about 12 months.</li>
          <li>Order, invoice, tax, payroll and accounting records are kept for the period required by applicable law, which is commonly eight years in India.</li>
          <li>Uploaded files, support records and account data are kept while the workspace is active and for a reasonable period afterwards.</li>
        </ul>
        <p>
          When an erasure request is executed, identifying fields are removed or anonymised from
          customer, contact, address, portal account and worker records, while financial and statutory
          records may be retained in anonymised form as required by law.
        </p>
      </>
    ),
  },
  {
    id: "security",
    title: "10. Security",
    body: (
      <>
        <p>
          We use technical and organisational measures designed to protect personal information,
          including tenant-scoped access, server-side role and permission checks, password hashing,
          optional multi-factor authentication, hashed session tokens, encrypted integration
          credentials where configured, HTTPS in production, restrictive security headers, rate
          limiting, access-controlled uploads and audit logging.
        </p>
        <p>
          No method of transmission or storage is completely secure. You are responsible for keeping
          your credentials confidential, using strong passwords, enabling multi-factor authentication
          where available, and telling us promptly if you suspect unauthorised access. If we become
          aware of a personal data breach that is likely to result in a risk to rights, we will notify
          affected organisations without undue delay and provide information needed for their own
          regulatory notifications.
        </p>
      </>
    ),
  },
  {
    id: "international-transfers",
    title: "11. International transfers",
    body: (
      <>
        <p>
          Sewio and its service providers may process information in countries other than the one in
          which it was collected. Where we transfer personal information across borders, we use
          appropriate safeguards required by applicable law, such as contractual data-protection
          clauses and provider commitments. You can contact us for more information about the
          safeguards used for a particular transfer.
        </p>
      </>
    ),
  },
  {
    id: "your-rights",
    title: "12. Your rights and choices",
    body: (
      <>
        <p>
          Depending on your location and the law that applies, you may have the right to:
        </p>
        <ul>
          <li>Access the personal information we hold about you and receive a copy.</li>
          <li>Correct inaccurate or incomplete information.</li>
          <li>Request deletion or anonymisation of information, subject to legal retention requirements.</li>
          <li>Restrict or object to certain processing, including direct marketing.</li>
          <li>Request portability of information you provided, where applicable.</li>
          <li>Withdraw consent where processing is based on consent.</li>
          <li>Lodge a complaint with a data protection authority.</li>
        </ul>
        <p>
          To exercise a right, contact us at <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>.
          If your information is held in a workspace operated by your organisation, we will refer your
          request to that organisation, which is responsible for deciding how to respond. We may need
          to verify your identity before acting. We will not discriminate against you for exercising a
          privacy right.
        </p>
        <p>
          Workspace owners and administrators can export core registers from Settings and can raise
          data-subject requests through the compliance tools where available. Buyers can delete their
          portal account; order and tax records remain with the supplier under its statutory retention
          obligations.
        </p>
      </>
    ),
  },
  {
    id: "children",
    title: "13. Children",
    body: (
      <>
        <p>
          Sewio is a business service and is not directed to children. We do not knowingly collect
          personal information from children. If you believe a child has provided information to us,
          contact us and we will take appropriate steps to delete it.
        </p>
      </>
    ),
  },
  {
    id: "changes",
    title: "14. Changes to this policy",
    body: (
      <>
        <p>
          We may update this policy to reflect changes in the service, law or our practices. The
          “Last updated” date at the top shows when it was last revised. If a change materially
          affects how we handle personal information, we will provide notice through the service, by
          email, or by another reasonable means before it takes effect. Where required, we will ask for
          renewed acceptance.
        </p>
      </>
    ),
  },
  {
    id: "contact",
    title: "15. Contact us",
    body: (
      <>
        <p>
          For privacy questions, requests or complaints, contact{" "}
          <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>. For general product support,
          contact <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>. If you are in India, you may
          also raise a grievance with our grievance contact through the privacy email address above.
          We aim to respond within a reasonable period and in any event within the time required by
          applicable law.
        </p>
      </>
    ),
  },
];

const termsSections: Section[] = [
  {
    id: "agreement",
    title: "1. Agreement to these terms",
    body: (
      <>
        <p>
          These Terms &amp; Conditions (“Terms”) govern access to and use of the Sewio website,
          applications, buyer storefront, buyer portal, worker portal and related services
          (collectively, the “Service”). By creating a workspace, accepting an invitation, accessing
          the Service or using it on behalf of an organisation, you agree to these Terms on your own
          behalf and on behalf of that organisation.
        </p>
        <p>
          If you do not agree to these Terms, do not use the Service. If you are accepting these Terms
          for an organisation, you represent that you have authority to bind that organisation. In
          these Terms, “Customer”, “you” and “your” refer to that organisation, and “User” refers to an
          individual who accesses the Service.
        </p>
      </>
    ),
  },
  {
    id: "service",
    title: "2. The Service",
    body: (
      <>
        <p>
          Sewio provides a cloud-based business management service for garment, textile and job-work
          operations, including modules for customers, quotations, orders, planning, production,
          inventory, procurement, quality, workforce, machines, billing, reporting, storefront and
          integrations. The exact features available depend on the plan, configuration and deployment
          selected by the Customer.
        </p>
        <p>
          We may improve, modify or discontinue features from time to time. We will use reasonable
          efforts to avoid materially reducing the core functionality of a paid plan during its term
          without notice.
        </p>
      </>
    ),
  },
  {
    id: "accounts",
    title: "3. Accounts, access and security",
    body: (
      <>
        <ul>
          <li>You must provide accurate account and business information and keep it up to date.</li>
          <li>You are responsible for all activity under your workspace and for the acts and omissions of your Users.</li>
          <li>You must keep credentials confidential, use strong passwords and enable multi-factor authentication where available.</li>
          <li>You must tell us promptly if you suspect unauthorised access or a security incident affecting your workspace.</li>
          <li>You are responsible for assigning roles and permissions appropriate to each User and for removing access when a User leaves your organisation.</li>
          <li>You must not share accounts between individuals or circumvent plan limits, permissions or technical controls.</li>
        </ul>
      </>
    ),
  },
  {
    id: "customer-data",
    title: "4. Customer data and responsibilities",
    body: (
      <>
        <p>
          You retain ownership of the business records, files and other content you submit to the
          Service (“Customer Data”). You grant us a limited licence to host, copy, process, transmit
          and display Customer Data as necessary to provide, secure and support the Service, to comply
          with law, and to perform our agreement with you.
        </p>
        <p>You are responsible for:</p>
        <ul>
          <li>The accuracy, quality and legality of Customer Data and the means by which you obtained it.</li>
          <li>Providing any notices and obtaining any consents required for your staff, buyers, workers and other data subjects.</li>
          <li>Ensuring that your use of the Service, including messaging, payment and integration features, complies with applicable law and third-party terms.</li>
          <li>Maintaining appropriate backups of information that is critical to your business, in addition to any backups we provide.</li>
          <li>Configuring the Service, including tax rates, invoice details, payroll rules and permissions, in a way that matches your legal and accounting obligations.</li>
        </ul>
        <p>
          Where we process personal data on your behalf, our data-processing terms apply. You are the
          controller and we are the processor for that data. Where we process information for our own
          purposes, we act as a controller as described in our Privacy Policy.
        </p>
      </>
    ),
  },
  {
    id: "acceptable-use",
    title: "5. Acceptable use",
    body: (
      <>
        <p>You must not, and must not permit anyone to:</p>
        <ul>
          <li>Use the Service in violation of law, regulation, court order or the rights of others.</li>
          <li>Upload or transmit malware, unlawful content, or content that infringes intellectual property, privacy or confidentiality rights.</li>
          <li>Attempt to gain unauthorised access to the Service, other tenants, accounts, systems or networks.</li>
          <li>Interfere with the integrity, performance or security of the Service, including through scraping, denial-of-service activity, probing or automated load that exceeds reasonable use.</li>
          <li>Reverse engineer, decompile or attempt to extract source code except where the law expressly permits it.</li>
          <li>Resell, sublicense, white-label or provide the Service to third parties except as expressly agreed in writing.</li>
          <li>Use the Service to send unsolicited bulk messages, commit fraud, or misrepresent identity or affiliation.</li>
          <li>Use the Service to store or process prohibited sensitive information without our prior written agreement.</li>
        </ul>
        <p>
          We may suspend or restrict access where we reasonably believe there is a security risk, a
          legal violation, non-payment or a breach of these Terms. Where practicable, we will notify
          you and allow you to remedy the issue.
        </p>
      </>
    ),
  },
  {
    id: "third-party",
    title: "6. Third-party services and integrations",
    body: (
      <>
        <p>
          The Service may connect with third-party products such as payment providers, calendars,
          messaging services, email providers and analytics tools. Third-party services are governed by
          their own terms and privacy policies. We are not responsible for the availability, security,
          accuracy or practices of third-party services, and we do not control their decisions to
          change or discontinue access. You are responsible for the accounts, credentials and fees
          associated with third-party services you choose to connect.
        </p>
      </>
    ),
  },
  {
    id: "fees",
    title: "7. Fees, billing and taxes",
    body: (
      <>
        <ul>
          <li>Fees, plan limits, billing periods and any applicable taxes are described at signup, in an order form or in the workspace.</li>
          <li>Unless otherwise agreed, fees are payable in advance and are non-refundable except where required by law or expressly stated.</li>
          <li>You authorise us and our payment providers to charge the payment method you provide, including recurring charges for renewals.</li>
          <li>You are responsible for keeping payment details current. Late or failed payments may result in suspension of the Service after notice.</li>
          <li>We may change fees for a future renewal period by giving reasonable notice. Changes do not apply retroactively to a period already paid.</li>
          <li>You are responsible for taxes, levies and duties associated with your purchase, other than taxes on our net income.</li>
        </ul>
      </>
    ),
  },
  {
    id: "trial",
    title: "8. Trials and beta features",
    body: (
      <>
        <p>
          We may offer free trials, evaluation access or beta features. Trials and beta features are
          provided for evaluation and may have limited functionality, usage limits or support. We may
          modify or end a trial or beta feature at any time. Unless stated otherwise, data in a trial
          workspace may be deleted after the trial ends if no paid plan is started. Beta features are
          provided “as is” and may be excluded from service commitments.
        </p>
      </>
    ),
  },
  {
    id: "ip",
    title: "9. Intellectual property",
    body: (
      <>
        <p>
          The Service, including software, design, text, graphics, logos, documentation, templates and
          underlying technology, is owned by us or our licensors and is protected by intellectual
          property laws. We grant you a limited, non-exclusive, non-transferable, revocable right to
          access and use the Service during your subscription, subject to these Terms.
        </p>
        <p>
          You retain all rights in Customer Data and in your own trademarks and content. You grant us
          permission to use your name and logo in a customer list or case study only where you have
          agreed to that use.
        </p>
        <p>
          If you provide feedback or suggestions, you grant us a perpetual, royalty-free right to use
          them to improve the Service, without obligation to you.
        </p>
      </>
    ),
  },
  {
    id: "confidentiality",
    title: "10. Confidentiality",
    body: (
      <>
        <p>
          Each party may receive confidential information from the other. The receiving party will use
          it only to perform the agreement, will protect it with reasonable care, and will not disclose
          it to third parties except to personnel and advisers who need to know it and are bound by
          confidentiality obligations, or where disclosure is required by law. These obligations do not
          apply to information that is public, independently developed, lawfully received from a third
          party, or required to be disclosed by a competent authority.
        </p>
      </>
    ),
  },
  {
    id: "availability",
    title: "11. Availability, support and maintenance",
    body: (
      <>
        <p>
          We will use reasonable efforts to keep the Service available and to perform maintenance in a
          way that minimises disruption. The Service may be unavailable during scheduled maintenance,
          emergency maintenance, provider outages or events beyond our reasonable control. Any service
          levels, support hours or credits apply only if expressly set out in an order form or a
          separate written agreement.
        </p>
        <p>
          Our public status page reports current and recent incidents. Support is provided through the
          channels identified in the workspace or on our website.
        </p>
      </>
    ),
  },
  {
    id: "disclaimer",
    title: "12. Disclaimers",
    body: (
      <>
        <p>
          To the maximum extent permitted by law, the Service is provided “as is” and “as available”.
          We disclaim all implied warranties, including merchantability, fitness for a particular
          purpose, title and non-infringement. We do not warrant that the Service will be uninterrupted,
          error-free or completely secure, or that it will meet every legal, tax or accounting
          requirement in your jurisdiction.
        </p>
        <p>
          The Service provides tools and information; it does not provide legal, tax, accounting or
          professional advice. You are responsible for reviewing outputs such as invoices, tax reports,
          payroll and statutory records and for obtaining professional advice where needed.
        </p>
      </>
    ),
  },
  {
    id: "liability",
    title: "13. Limitation of liability",
    body: (
      <>
        <p>
          To the maximum extent permitted by law, neither party will be liable for indirect,
          incidental, special, consequential or punitive damages, or for lost profits, lost revenue,
          loss of goodwill, loss of data or business interruption, even if advised of the possibility.
        </p>
        <p>
          To the maximum extent permitted by law, our aggregate liability arising out of or relating to
          the Service or these Terms will not exceed the amounts paid or payable by the Customer for
          the Service in the twelve months preceding the event giving rise to the claim. Where the law
          does not allow a limitation, the limitation applies to the fullest extent permitted.
        </p>
        <p>
          Nothing in these Terms limits liability for fraud, wilful misconduct, death or personal
          injury caused by negligence, or any other liability that cannot lawfully be limited.
        </p>
      </>
    ),
  },
  {
    id: "indemnity",
    title: "14. Indemnity",
    body: (
      <>
        <p>
          To the extent permitted by law, you agree to defend, indemnify and hold harmless Sewio and
          its personnel from claims, damages, losses, liabilities and expenses arising out of your
          Customer Data, your use of the Service in violation of these Terms or applicable law, or your
          infringement of a third party’s rights. We will promptly notify you of a covered claim and
          reasonably cooperate in its defence, at your expense.
        </p>
      </>
    ),
  },
  {
    id: "term",
    title: "15. Term, termination and data export",
    body: (
      <>
        <p>
          These Terms apply for as long as you access the Service. A subscription continues for the
          billing period selected and renews unless cancelled in accordance with the applicable plan
          terms. Either party may terminate for material breach if the breach is not remedied within a
          reasonable period after written notice, or immediately where the breach is incapable of
          remedy or where required by law.
        </p>
        <p>
          On termination or expiry, your right to use the Service ends. You may export Customer Data
          using the export tools available in the workspace before access ends. We may retain Customer
          Data for a reasonable period to allow renewal or export, and longer where required by law,
          for backup and disaster recovery, or to resolve disputes. After that period, we may delete or
          anonymise Customer Data. Statutory financial records may be retained as required by law.
        </p>
        <p>
          Fees payable before termination remain payable, and any refunds are governed by the
          applicable plan or order form and by mandatory law.
        </p>
      </>
    ),
  },
  {
    id: "changes-terms",
    title: "16. Changes to these Terms",
    body: (
      <>
        <p>
          We may update these Terms from time to time. The “Last updated” date shows the latest
          revision. If a change materially affects your rights or obligations, we will provide notice
          through the Service, by email or by another reasonable means before it takes effect. Changes
          apply to the next billing period unless required sooner by law. If you do not agree to a
          change, you may stop using the Service; continued use after the effective date means you
          accept the updated Terms.
        </p>
      </>
    ),
  },
  {
    id: "governing-law",
    title: "17. Governing law and disputes",
    body: (
      <>
        <p>
          These Terms are governed by the laws of India, without regard to conflict-of-law rules. The
          parties will first attempt in good faith to resolve any dispute through discussion and, where
          appropriate, written notice. Subject to applicable law, the courts at the operator’s
          registered office in India will have exclusive jurisdiction over disputes arising out of or
          relating to these Terms or the Service.
        </p>
        <p>
          Nothing in this section prevents either party from seeking interim or injunctive relief in a
          court of competent jurisdiction, or from exercising a right that cannot be waived under
          mandatory consumer or data-protection law.
        </p>
      </>
    ),
  },
  {
    id: "general",
    title: "18. General",
    body: (
      <>
        <ul>
          <li>These Terms and any order form, data-processing terms and policies referenced in them form the entire agreement between the parties and supersede prior discussions on the same subject.</li>
          <li>If a provision is held invalid or unenforceable, the remaining provisions continue in effect.</li>
          <li>A failure to enforce a provision is not a waiver of the right to enforce it later.</li>
          <li>You may not assign these Terms without our prior written consent. We may assign them in connection with a merger, acquisition or transfer of the Service.</li>
          <li>Neither party is liable for delay or failure caused by events beyond its reasonable control, excluding payment obligations.</li>
          <li>Notices to us must be sent to the contact address below. Notices to you may be sent to the email address registered for your workspace.</li>
        </ul>
      </>
    ),
  },
  {
    id: "contact-terms",
    title: "19. Contact",
    body: (
      <>
        <p>
          Questions about these Terms should be sent to{" "}
          <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>. Privacy questions should be sent to{" "}
          <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>.
        </p>
      </>
    ),
  },
];

function LegalLayout({
  kind,
  title,
  intro,
  sections,
}: {
  kind: LegalKind;
  title: string;
  intro: string;
  sections: Section[];
}) {
  const auth = siteURL("auth");

  return (
    <div className="legal-page">
      <header className="legal-nav">
        <a className="legal-brand" href="/">
          <img src={sewioLogo} alt="Sewio" />
        </a>
        <nav className="legal-nav-links" aria-label="Legal">
          <a className={kind === "privacy" ? "is-active" : undefined} href="/privacy">Privacy</a>
          <a className={kind === "terms" ? "is-active" : undefined} href="/terms">Terms</a>
          <a href="/">Home</a>
        </nav>
        <a className="btn btn-primary btn-sm" href={auth}>Open workspace</a>
      </header>

      <main className="legal-main">
        <div className="legal-hero">
          <span className="landing-eyebrow">Legal</span>
          <h1>{title}</h1>
          <p>{intro}</p>
          <span className="legal-updated">Last updated: {LAST_UPDATED}</span>
        </div>

        <div className="legal-layout">
          <aside className="legal-toc" aria-label="On this page">
            <strong>On this page</strong>
            <ol>
              {sections.map((section) => (
                <li key={section.id}>
                  <a href={`#${section.id}`}>{section.title.replace(/^\d+\.\s*/, "")}</a>
                </li>
              ))}
            </ol>
          </aside>

          <article className="legal-body">
            {sections.map((section) => (
              <section key={section.id} id={section.id}>
                <h2>{section.title}</h2>
                {section.body}
              </section>
            ))}

            <div className="legal-switch">
              {kind === "privacy" ? (
                <p>
                  Looking for the rules that apply when you use Sewio? Read our{" "}
                  <a href="/terms">Terms &amp; Conditions</a>.
                </p>
              ) : (
                <p>
                  Want to know how we handle personal information? Read our{" "}
                  <a href="/privacy">Privacy Policy</a>.
                </p>
              )}
            </div>
          </article>
        </div>
      </main>

      <footer className="legal-footer">
        <div>
          <a className="legal-brand" href="/">
            <img src={sewioLogo} alt="Sewio" />
          </a>
          <p>Software for garment units that would rather make than reconcile.</p>
        </div>
        <div className="legal-footer-links">
          <a href="/privacy">Privacy Policy</a>
          <a href="/terms">Terms &amp; Conditions</a>
          <a href={`mailto:${CONTACT_EMAIL}`}>Contact privacy</a>
          <a href={`mailto:${SUPPORT_EMAIL}`}>Support</a>
        </div>
        <small>© {new Date().getFullYear()} Sewio. All rights reserved.</small>
      </footer>
    </div>
  );
}

export function LegalPage({ kind }: { kind: LegalKind }) {
  if (kind === "terms") {
    return (
      <LegalLayout
        kind="terms"
        title="Terms & Conditions"
        intro="The agreement between your organisation and Sewio for access to and use of the Service."
        sections={termsSections}
      />
    );
  }

  return (
    <LegalLayout
      kind="privacy"
      title="Privacy Policy"
      intro="How Sewio collects, uses, shares and protects personal information across the website, workspace, portals and storefront."
      sections={privacySections}
    />
  );
}
