/**
 * ContractCard — displays a verified contract to the worker.
 *
 * Shows:
 *  - Tamper status banner (green = intact, red = tampered)
 *  - Job category, destination country, salary, duration
 *  - Link to full contract PDF on IPFS
 *  - Acknowledge button (if PendingWorkerAck)
 *  - Raise dispute button (if Active)
 *
 * All text is translated via react-i18next. The worker app ships with
 * translations in: en, ar, tl (Tagalog), ne (Nepali), am (Amharic), id.
 */

import React from 'react';
import {
  View,
  Text,
  StyleSheet,
  TouchableOpacity,
  Linking,
  ScrollView,
} from 'react-native';
import { useTranslation } from 'react-i18next';
import { ContractVerifyResponse } from '../services/api';

interface Props {
  contract: ContractVerifyResponse;
  onRescan: () => void;
  onAcknowledge?: () => void;
  onDispute?: () => void;
}

export function ContractCard({ contract, onRescan, onAcknowledge, onDispute }: Props) {
  const { t } = useTranslation();

  const salaryUSDC = contract.monthlySalaryUsdc.toFixed(2);

  return (
    <ScrollView contentContainerStyle={styles.container}>

      {/* Status banner */}
      <View style={[styles.banner, contract.isIntact ? styles.bannerOk : styles.bannerBad]}>
        <Text style={styles.bannerText}>
          {contract.isIntact ? t('contract.intact') : t('contract.tampered')}
        </Text>
      </View>

      {/* Contract details */}
      <View style={styles.card}>
        <Row label={t('contract.jobCategory')} value={t(`jobCategory.${contract.jobCategory}`)} />
        <Row label={t('contract.destination')} value={contract.destinationCountry} />
        <Row label={t('contract.salary')} value={`$${salaryUSDC} USDC / ${t('contract.month')}`} />
        <Row label={t('contract.duration')} value={`${contract.durationMonths} ${t('contract.months')}`} />
        <Row label={t('contract.status')} value={t(`status.${contract.status}`)} />
        <Row
          label={t('contract.committedAt')}
          value={new Date(contract.committedAt).toLocaleDateString()}
        />
        {contract.acknowledgedAt && (
          <Row
            label={t('contract.acknowledgedAt')}
            value={new Date(contract.acknowledgedAt).toLocaleDateString()}
          />
        )}
      </View>

      {/* View full contract */}
      <TouchableOpacity
        style={styles.linkBtn}
        onPress={() => Linking.openURL(contract.termsUrl)}
      >
        <Text style={styles.linkText}>{t('contract.viewFullTerms')}</Text>
      </TouchableOpacity>

      {/* Acknowledge button */}
      {onAcknowledge && (
        <TouchableOpacity style={styles.primaryBtn} onPress={onAcknowledge}>
          <Text style={styles.primaryBtnText}>{t('contract.acknowledge')}</Text>
        </TouchableOpacity>
      )}

      {/* Raise dispute button */}
      {onDispute && (
        <TouchableOpacity style={styles.disputeBtn} onPress={onDispute}>
          <Text style={styles.disputeBtnText}>{t('contract.raiseDispute')}</Text>
        </TouchableOpacity>
      )}

      {/* Rescan */}
      <TouchableOpacity style={styles.secondaryBtn} onPress={onRescan}>
        <Text style={styles.secondaryBtnText}>{t('scan.scanAnother')}</Text>
      </TouchableOpacity>

    </ScrollView>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <View style={styles.row}>
      <Text style={styles.label}>{label}</Text>
      <Text style={styles.value}>{value}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  container: { padding: 16, paddingBottom: 48 },
  banner: {
    borderRadius: 8,
    padding: 14,
    marginBottom: 16,
    alignItems: 'center',
  },
  bannerOk: { backgroundColor: '#E8F5E9' },
  bannerBad: { backgroundColor: '#FFEBEE' },
  bannerText: { fontSize: 17, fontWeight: '700', color: '#1B5E20' },
  card: {
    backgroundColor: '#fff',
    borderRadius: 10,
    padding: 16,
    elevation: 2,
    shadowColor: '#000',
    shadowOpacity: 0.08,
    shadowRadius: 4,
    marginBottom: 16,
  },
  row: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    paddingVertical: 8,
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderBottomColor: '#E0E0E0',
  },
  label: { color: '#757575', fontSize: 14, flex: 1 },
  value: { color: '#212121', fontSize: 14, fontWeight: '500', flex: 1, textAlign: 'right' },
  linkBtn: { alignItems: 'center', paddingVertical: 12 },
  linkText: { color: '#1565C0', fontSize: 15, textDecorationLine: 'underline' },
  primaryBtn: {
    backgroundColor: '#1565C0',
    borderRadius: 8,
    padding: 15,
    alignItems: 'center',
    marginBottom: 10,
  },
  primaryBtnText: { color: '#fff', fontSize: 16, fontWeight: '700' },
  disputeBtn: {
    backgroundColor: '#fff',
    borderRadius: 8,
    padding: 14,
    alignItems: 'center',
    borderWidth: 1.5,
    borderColor: '#C62828',
    marginBottom: 10,
  },
  disputeBtnText: { color: '#C62828', fontSize: 15, fontWeight: '600' },
  secondaryBtn: { alignItems: 'center', paddingVertical: 10 },
  secondaryBtnText: { color: '#757575', fontSize: 14 },
});
