import math

# Top 30 raw frequencies from context
raw_data = {
    'Đảng ủy': 4421, 'Bộ Quốc phòng': 4142, 'Bộ CHQS': 3419, 'LLVT': 3331,
    'hội nghị': 3000, 'bí thư': 2500, 'đại tá': 2000, 'quân đội': 1800,
    'chiến sĩ': 1500, 'quốc phòng': 1200, 'an ninh': 1000, 'BTL86': 500,
    'TTXVN': 450, 'chính trị': 800, 'văn hóa': 700, 'thể thao': 600,
    'pháp luật': 550, 'kinh tế': 400, 'đời sống': 350, 'quốc tế': 300,
    'liệt sĩ': 250, 'thông tin': 200, 'đất nước': 150, 'con người': 100,
    'tây bắc': 90, 'quân sự': 80, 'đại hội': 70, 'liên hợp quốc': 60,
    'biến đổi khí hậu': 50, 'chuyển đổi số': 40
}

# Heuristic IDF: log(N / (df + 1))
# N = 1000 (total documents proxy)
# df = frequency in general corpus (proxy)
# Common words have high df, rare have low df
general_corpus_df = {
    'Đảng ủy': 500, 'Bộ Quốc phòng': 300, 'Bộ CHQS': 100, 'LLVT': 50,
    'hội nghị': 800, 'bí thư': 600, 'đại tá': 400, 'quân đội': 300,
    'chiến sĩ': 200, 'quốc phòng': 250, 'an ninh': 200, 'BTL86': 10,
    'TTXVN': 10, 'chính trị': 400, 'văn hóa': 500, 'thể thao': 400,
    'pháp luật': 300, 'kinh tế': 400, 'đời sống': 300, 'quốc tế': 200,
    'liệt sĩ': 50, 'thông tin': 500, 'đất nước': 300, 'con người': 200,
    'tây bắc': 20, 'quân sự': 100, 'đại hội': 300, 'liên hợp quốc': 100,
    'biến đổi khí hậu': 20, 'chuyển đổi số': 20
}

N = 1000
results = []

for phrase, tf in raw_data.items():
    df = general_corpus_df.get(phrase, 50) # Default df for unknown
    idf = math.log(N / (df + 1))
    tfidf = tf * idf
    results.append({'phrase': phrase, 'tf': tf, 'idf': round(idf, 2), 'tfidf': round(tfidf, 2)})

# Sort by TF-IDF descending
results.sort(key=lambda x: x['tfidf'], reverse=True)

print(f"{'Phrase':<20} | {'TF':<6} | {'IDF':<6} | {'TF-IDF':<10}")
print("-" * 50)
for r in results[:20]:
    print(f"{r['phrase']:<20} | {r['tf']:<6} | {r['idf']:<6} | {r['tfidf']:<10}")
